package chipset

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"time"
)

// DefaultSocket is where the commands find the engine. A command is run
// by an agent with an empty environment, so the path cannot be passed to
// it and has to be one both sides know.
const DefaultSocket = "/run/chipset-tools.sock"

// call is one command line, as a command sends it to the engine.
type call struct {
	Tool string   `json:"tool"`
	Args []string `json:"args"`
}

// Serve answers command lines on a Unix socket until ctx ends, and reads
// the tree every tick in between so the log keeps up with the home.
func Serve(ctx context.Context, e *Engine, socket string, tick time.Duration) error {
	_ = os.Remove(socket)
	l, err := net.Listen("unix", socket)
	if err != nil {
		return err
	}
	// Whoever the agent runs as has to reach it.
	if err := os.Chmod(socket, 0o666); err != nil {
		_ = l.Close()
		return err
	}
	go func() {
		<-ctx.Done()
		_ = l.Close()
	}()
	go func() {
		t := time.NewTicker(tick)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				_ = e.Tick()
			}
		}
	}()
	for {
		conn, err := l.Accept()
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			return err
		}
		go func() {
			defer func() { _ = conn.Close() }()
			_ = conn.SetDeadline(time.Now().Add(10 * time.Second))
			var c call
			if err := json.NewDecoder(conn).Decode(&c); err != nil {
				return
			}
			_ = json.NewEncoder(conn).Encode(e.Run(c.Tool, c.Args))
		}()
	}
}

// Call sends one command line to the engine and returns its answer.
func Call(socket, tool string, args []string) (Result, error) {
	conn, err := net.DialTimeout("unix", socket, 5*time.Second)
	if err != nil {
		return Result{}, err
	}
	defer func() { _ = conn.Close() }()
	_ = conn.SetDeadline(time.Now().Add(10 * time.Second))
	if err := json.NewEncoder(conn).Encode(call{Tool: tool, Args: args}); err != nil {
		return Result{}, err
	}
	var r Result
	if err := json.NewDecoder(conn).Decode(&r); err != nil {
		return Result{}, err
	}
	return r, nil
}

// ControlTree reads a simulated gateway's Wi-Fi from cpe-sim's local
// control API. With no id it reads the first gateway the simulator has.
func ControlTree(base, id string) func() (map[string]string, error) {
	client := &http.Client{Timeout: 5 * time.Second}
	get := func(path string, into any) error {
		res, err := client.Get(base + path)
		if err != nil {
			return err
		}
		defer func() { _ = res.Body.Close() }()
		if res.StatusCode != http.StatusOK {
			return fmt.Errorf("%s: %s", path, res.Status)
		}
		return json.NewDecoder(res.Body).Decode(into)
	}
	return func() (map[string]string, error) {
		if id == "" {
			var list struct {
				CPEs []struct {
					ID string `json:"id"`
				} `json:"cpes"`
			}
			if err := get("/cpes", &list); err != nil {
				return nil, err
			}
			if len(list.CPEs) == 0 {
				return nil, errors.New("the simulator has no gateway")
			}
			id = list.CPEs[0].ID
		}
		var body struct {
			Parameters map[string]string `json:"parameters"`
		}
		q := url.Values{"path": {"Device.WiFi.", "Device.DeviceInfo."}}
		if err := get("/cpes/"+url.PathEscape(id)+"/parameters?"+q.Encode(), &body); err != nil {
			return nil, err
		}
		return body.Parameters, nil
	}
}
