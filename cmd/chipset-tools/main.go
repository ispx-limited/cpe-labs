// Command chipset-tools stands in for a Wi-Fi chipset's command line
// tools on a simulated gateway.
//
// Run as serve it is the engine: it reads the gateway cpe-sim simulates
// and answers command lines. Installed under a tool's name (wl, acs_cli2,
// iw) it is that tool: it passes its arguments to the engine and prints
// the answer, with the exit code the engine gives. See
// docs/guides/chipset.md.
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"slices"
	"syscall"
	"time"

	"github.com/ispx-limited/cpe-labs/internal/chipset"
)

func main() {
	name := filepath.Base(os.Args[0])
	if name != "chipset-tools" {
		os.Exit(tool(name, os.Args[1:]))
	}
	if len(os.Args) < 2 {
		usage()
	}
	switch os.Args[1] {
	case "serve":
		os.Exit(serve(os.Args[2:]))
	case "interfaces":
		os.Exit(interfaces(os.Args[2:]))
	case "run":
		if len(os.Args) < 3 {
			usage()
		}
		os.Exit(tool(os.Args[2], os.Args[3:]))
	}
	usage()
}

func usage() {
	fmt.Fprintln(os.Stderr, "usage: chipset-tools serve|interfaces [flags], or chipset-tools run TOOL [ARG...]")
	os.Exit(2)
}

// tool is this program under a tool's name.
func tool(name string, args []string) int {
	socket := chipset.DefaultSocket
	if v := os.Getenv("CHIPSET_TOOLS_SOCKET"); v != "" {
		socket = v
	}
	r, err := chipset.Call(socket, name, args)
	if err != nil {
		fmt.Fprintf(os.Stderr, "%s: %v\n", name, err)
		return 1
	}
	_, _ = os.Stdout.WriteString(r.Stdout)
	_, _ = os.Stderr.WriteString(r.Stderr)
	return r.Code
}

type common struct {
	family  string
	control string
	cpe     string
}

func (c *common) flags(fs *flag.FlagSet) {
	fs.StringVar(&c.family, "family", string(chipset.BroadcomWL), "the chipset's tools: broadcom-wl or qualcomm-iw")
	fs.StringVar(&c.control, "control", "http://127.0.0.1:9100", "cpe-sim's local control API")
	fs.StringVar(&c.cpe, "cpe", "", "the gateway's simulator id or serial number (default: the first)")
}

func (c *common) engine() (*chipset.Engine, error) {
	f := chipset.Family(c.family)
	if !slices.Contains(chipset.Families, f) {
		return nil, fmt.Errorf("unknown family %q", c.family)
	}
	return &chipset.Engine{Family: f, Tree: chipset.ControlTree(c.control, c.cpe)}, nil
}

func serve(args []string) int {
	var c common
	fs := flag.NewFlagSet("serve", flag.ExitOnError)
	c.flags(fs)
	socket := fs.String("socket", chipset.DefaultSocket, "the Unix socket the tools reach the engine on")
	logPath := fs.String("log", "", "the gateway's system log, which gains a line when a client leaves (empty: none)")
	tick := fs.Duration("tick", 15*time.Second, "how often the gateway is read between commands")
	_ = fs.Parse(args)

	e, err := c.engine()
	if err != nil {
		fmt.Fprintln(os.Stderr, "chipset-tools:", err)
		return 2
	}
	if *logPath != "" {
		f, err := os.OpenFile(*logPath, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
		if err != nil {
			fmt.Fprintln(os.Stderr, "chipset-tools:", err)
			return 1
		}
		defer func() { _ = f.Close() }()
		e.Log = f
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := chipset.Serve(ctx, e, *socket, *tick); err != nil {
		fmt.Fprintln(os.Stderr, "chipset-tools:", err)
		return 1
	}
	return 0
}

// interfaces prints the network interfaces the gateway has for its
// networks, one a line, for whatever creates them.
func interfaces(args []string) int {
	var c common
	fs := flag.NewFlagSet("interfaces", flag.ExitOnError)
	c.flags(fs)
	_ = fs.Parse(args)
	e, err := c.engine()
	if err != nil {
		fmt.Fprintln(os.Stderr, "chipset-tools:", err)
		return 2
	}
	h, err := e.Home()
	if err != nil {
		fmt.Fprintln(os.Stderr, "chipset-tools:", err)
		return 1
	}
	for _, name := range e.Family.Interfaces(h) {
		fmt.Println(name)
	}
	return 0
}
