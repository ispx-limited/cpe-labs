// Command usp-service runs an app manifest as a TR-369 USP Service: it
// connects to the USP Broker on the gateway it runs on, registers the
// data model the manifest declares, and answers the Broker's Get, Set,
// Add, Delete, GetSupportedDM and subscriptions for it, with the
// manifest's generators moving its values.
//
// It is the container half of an app, in the shape a gateway that runs
// containers expects one: the gateway mounts its Broker's socket into
// the container, the app registers its objects, and from then on a
// Controller reads and writes them through the gateway's own agent as
// though the gateway had always had them.
package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"log/syslog"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"github.com/ispx-limited/cpe-labs/internal/cpelog"
	"github.com/ispx-limited/cpe-labs/internal/cperng"
	"github.com/ispx-limited/cpe-labs/internal/generators"
	"github.com/ispx-limited/cpe-labs/internal/paramtree"
	uspagent "github.com/ispx-limited/cpe-labs/internal/usp/agent"
	"github.com/ispx-limited/cpe-labs/internal/usp/mtp/uds"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "usp-service:", err)
		os.Exit(1)
	}
}

func env(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func run() error {
	manifestPath := flag.String("manifest", env("USP_SERVICE_MANIFEST", "/app/manifest.yaml"), "app manifest to serve")
	socket := flag.String("socket", env("USP_SERVICE_SOCKET", "/run/usp/broker_controller_path"), "the USP Broker's Controller socket")
	endpointID := flag.String("endpoint-id", env("USP_SERVICE_ENDPOINT_ID", ""), "this Service's endpoint id (default proto::<app name>)")
	register := flag.String("register", env("USP_SERVICE_REGISTER", ""), "comma-separated paths to register (default the manifest's objects under Device.)")
	logLevel := flag.String("log-level", env("USP_SERVICE_LOG_LEVEL", "info"), "debug, info, warn or error")
	flag.Parse()

	// A gateway's container runtime usually discards a container's
	// stdout and gives it a syslog socket instead, so the log goes there
	// too when there is one: it is how a vendor sees their app in the
	// gateway's own log.
	var out io.Writer = os.Stderr
	if w, err := syslog.Dial("unixgram", "/dev/log", syslog.LOG_INFO|syslog.LOG_DAEMON, "usp-service"); err == nil {
		out = io.MultiWriter(os.Stderr, w)
	}
	log, err := cpelog.New(cpelog.Options{Level: *logLevel, Writer: out})
	if err != nil {
		return err
	}

	f, err := os.Open(*manifestPath)
	if err != nil {
		return err
	}
	manifest, err := paramtree.LoadAppManifest(f, *manifestPath)
	_ = f.Close()
	if err != nil {
		return err
	}

	eid := *endpointID
	if eid == "" {
		eid = "proto::" + manifest.App.Name
	}
	paths, err := registrationPaths(manifest.Tree, *register)
	if err != nil {
		return err
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	gens, err := generators.NewRunner(generators.RunnerOptions{
		Logger: log,
		Tree:   manifest.Tree,
		RNG:    cperng.New(0).ForCPE(eid),
	})
	if err != nil {
		return err
	}
	for _, g := range manifest.Generators {
		if addErr := gens.AddConfig(g); addErr != nil {
			return fmt.Errorf("generator %s: %w", g.Path, addErr)
		}
	}
	if err = gens.Start(ctx); err != nil {
		return err
	}
	defer func() { _ = gens.Stop(context.Background()) }()

	transport, err := uds.New(uds.Config{SocketPath: *socket, EndpointID: eid, Logger: log})
	if err != nil {
		return err
	}
	runner, err := uspagent.NewRunner(uspagent.Config{
		Identity:  uspagent.Identity{EndpointID: eid},
		Tree:      manifest.Tree,
		Transport: transport,
		Register:  paths,
		Logger:    log,
	})
	if err != nil {
		return err
	}
	log.Info("usp-service: starting",
		"app", manifest.App.Name, "version", manifest.App.Version,
		"endpoint_id", eid, "socket", *socket, "register", paths)
	return runner.Run(ctx)
}

// registrationPaths is what the Service registers: the explicit list,
// or every object the manifest declares directly under Device., which
// is the data model the app adds to the gateway.
func registrationPaths(tree *paramtree.Tree, explicit string) ([]string, error) {
	if explicit != "" {
		var out []string
		for _, p := range strings.Split(explicit, ",") {
			if p = strings.TrimSpace(p); p != "" {
				out = append(out, p)
			}
		}
		return out, nil
	}
	children, err := tree.Children("Device.")
	if err != nil {
		return nil, fmt.Errorf("the manifest declares nothing under Device.: %w", err)
	}
	var out []string
	for _, c := range children {
		name := strings.TrimSuffix(c.Name, ".")
		if !strings.HasPrefix(name, "Device.") {
			name = "Device." + name
		}
		out = append(out, name+".")
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("the manifest declares nothing under Device. to register")
	}
	return out, nil
}
