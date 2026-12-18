package cr_test

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ispx-limited/cpe-labs/internal/cwmp/cr"
)

// testLogger returns a slog.Logger that drops everything (silent in
// tests). Tests that need to observe logs can override.
func testLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

// startListener builds a Listener bound to 127.0.0.1:0, registers the
// given endpoint, starts it, and returns it plus a cleanup func.
func startListener(t *testing.T, ep cr.Endpoint) *cr.Listener {
	t.Helper()
	l, err := cr.NewListener(cr.ListenerOptions{
		BindAddr: "127.0.0.1:0",
		Logger:   testLogger(),
	})
	if err != nil {
		t.Fatalf("NewListener: %v", err)
	}
	if err := l.Register(ep); err != nil {
		t.Fatalf("Register: %v", err)
	}
	if err := l.Start(); err != nil {
		t.Fatalf("Start: %v", err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = l.Shutdown(ctx)
	})
	return l
}

func TestListenerGET200(t *testing.T) {
	t.Parallel()

	var fired atomic.Int32
	l := startListener(t, cr.Endpoint{
		Path: "/cr",
		OnRequest: func(_ context.Context) {
			fired.Add(1)
		},
	})

	resp, err := http.Get(l.URL("/cr"))
	if err != nil {
		t.Fatalf("GET: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		t.Errorf("status = %d, want 200", resp.StatusCode)
	}
	if got := fired.Load(); got != 1 {
		t.Errorf("OnRequest fired %d times, want 1", got)
	}
}

func TestListenerWrongMethod(t *testing.T) {
	t.Parallel()

	l := startListener(t, cr.Endpoint{
		Path:      "/cr",
		OnRequest: func(_ context.Context) {},
	})

	resp, err := http.Post(l.URL("/cr"), "text/plain", strings.NewReader(""))
	if err != nil {
		t.Fatalf("POST: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusMethodNotAllowed {
		t.Errorf("status = %d, want 405", resp.StatusCode)
	}
	if got := resp.Header.Get("Allow"); got != http.MethodGet {
		t.Errorf("Allow = %q, want GET", got)
	}
}

func TestListenerUnknownPath(t *testing.T) {
	t.Parallel()

	l := startListener(t, cr.Endpoint{
		Path:      "/cr",
		OnRequest: func(_ context.Context) {},
	})

	resp, err := http.Get(l.URL("/xyz"))
	if err != nil {
		t.Fatalf("GET: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusNotFound {
		t.Errorf("status = %d, want 404", resp.StatusCode)
	}
}

// denyAuth always rejects.
type denyAuth struct {
	challenged atomic.Int32
}

func (d *denyAuth) Authenticate(w http.ResponseWriter, _ *http.Request) bool {
	w.Header().Set("WWW-Authenticate", `Basic realm="cpe-labs"`)
	d.challenged.Add(1)
	return false
}

func TestListenerAuthDeny(t *testing.T) {
	t.Parallel()

	auth := &denyAuth{}
	var fired atomic.Int32
	l := startListener(t, cr.Endpoint{
		Path: "/cr",
		OnRequest: func(_ context.Context) {
			fired.Add(1)
		},
		Auth: auth,
	})

	resp, err := http.Get(l.URL("/cr"))
	if err != nil {
		t.Fatalf("GET: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Errorf("status = %d, want 401", resp.StatusCode)
	}
	if got := resp.Header.Get("WWW-Authenticate"); !strings.HasPrefix(got, "Basic") {
		t.Errorf("WWW-Authenticate = %q, want a Basic challenge", got)
	}
	if got := fired.Load(); got != 0 {
		t.Errorf("OnRequest fired %d times, want 0", got)
	}
}

// allowAuth always permits.
type allowAuth struct{}

func (allowAuth) Authenticate(_ http.ResponseWriter, _ *http.Request) bool { return true }

func TestListenerAuthAllow(t *testing.T) {
	t.Parallel()

	var fired atomic.Int32
	l := startListener(t, cr.Endpoint{
		Path: "/cr",
		OnRequest: func(_ context.Context) {
			fired.Add(1)
		},
		Auth: allowAuth{},
	})

	resp, err := http.Get(l.URL("/cr"))
	if err != nil {
		t.Fatalf("GET: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		t.Errorf("status = %d, want 200", resp.StatusCode)
	}
	if got := fired.Load(); got != 1 {
		t.Errorf("OnRequest fired %d times, want 1", got)
	}
}

func TestListenerURLAfterStart(t *testing.T) {
	t.Parallel()

	l := startListener(t, cr.Endpoint{
		Path:      "/cr",
		OnRequest: func(_ context.Context) {},
	})
	got := l.URL("/cr")
	if !strings.HasPrefix(got, "http://127.0.0.1:") {
		t.Errorf("URL = %q, want prefix http://127.0.0.1:", got)
	}
	if !strings.HasSuffix(got, "/cr") {
		t.Errorf("URL = %q, want suffix /cr", got)
	}
}

func TestListenerURLBindAllAddrs(t *testing.T) {
	t.Parallel()

	l, err := cr.NewListener(cr.ListenerOptions{
		BindAddr: "0.0.0.0:0",
		Logger:   testLogger(),
	})
	if err != nil {
		t.Fatalf("NewListener: %v", err)
	}
	if err := l.Register(cr.Endpoint{
		Path:      "/cr",
		OnRequest: func(_ context.Context) {},
	}); err != nil {
		t.Fatalf("Register: %v", err)
	}
	if err := l.Start(); err != nil {
		t.Fatalf("Start: %v", err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = l.Shutdown(ctx)
	})

	got := l.URL("/cr")
	if !strings.HasPrefix(got, "http://127.0.0.1:") {
		t.Errorf("URL = %q, want prefix http://127.0.0.1: (rewrite from 0.0.0.0)", got)
	}
}

func TestListenerShutdownWaitsForInFlight(t *testing.T) {
	t.Parallel()

	started := make(chan struct{})
	finish := make(chan struct{})
	l := startListener(t, cr.Endpoint{
		Path: "/cr",
		OnRequest: func(_ context.Context) {
			close(started)
			<-finish
		},
	})

	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		resp, err := http.Get(l.URL("/cr"))
		if err == nil {
			_ = resp.Body.Close()
		}
	}()

	<-started

	// Initiate shutdown while OnRequest is blocked.
	shutdownDone := make(chan error, 1)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		shutdownDone <- l.Shutdown(ctx)
	}()

	// Shutdown should not return until OnRequest unblocks.
	select {
	case <-shutdownDone:
		t.Fatal("Shutdown returned before in-flight handler completed")
	case <-time.After(100 * time.Millisecond):
		// expected
	}
	close(finish)
	if err := <-shutdownDone; err != nil {
		t.Errorf("Shutdown: %v", err)
	}
	wg.Wait()
}

func TestListenerRegisterDuplicate(t *testing.T) {
	t.Parallel()

	l, err := cr.NewListener(cr.ListenerOptions{
		BindAddr: "127.0.0.1:0",
		Logger:   testLogger(),
	})
	if err != nil {
		t.Fatal(err)
	}
	if regErr := l.Register(cr.Endpoint{
		Path:      "/cr",
		OnRequest: func(_ context.Context) {},
	}); regErr != nil {
		t.Fatal(regErr)
	}
	err = l.Register(cr.Endpoint{
		Path:      "/cr",
		OnRequest: func(_ context.Context) {},
	})
	if err == nil {
		t.Fatal("expected error on duplicate path")
	}
}

func TestListenerRegisterEmptyPath(t *testing.T) {
	t.Parallel()

	l, err := cr.NewListener(cr.ListenerOptions{
		BindAddr: "127.0.0.1:0",
		Logger:   testLogger(),
	})
	if err != nil {
		t.Fatal(err)
	}
	err = l.Register(cr.Endpoint{
		OnRequest: func(_ context.Context) {},
	})
	if err == nil {
		t.Fatal("expected error on empty path")
	}
}

func TestListenerRegisterNilOnRequest(t *testing.T) {
	t.Parallel()

	l, err := cr.NewListener(cr.ListenerOptions{
		BindAddr: "127.0.0.1:0",
		Logger:   testLogger(),
	})
	if err != nil {
		t.Fatal(err)
	}
	err = l.Register(cr.Endpoint{Path: "/cr"})
	if err == nil {
		t.Fatal("expected error on nil OnRequest")
	}
}

func TestNewListenerRejectsEmptyBindAddr(t *testing.T) {
	t.Parallel()

	_, err := cr.NewListener(cr.ListenerOptions{
		Logger: testLogger(),
	})
	if err == nil {
		t.Fatal("expected error on empty BindAddr")
	}
}

func TestNewListenerRejectsNilLogger(t *testing.T) {
	t.Parallel()

	_, err := cr.NewListener(cr.ListenerOptions{
		BindAddr: "127.0.0.1:0",
	})
	if err == nil {
		t.Fatal("expected error on nil Logger")
	}
}

// TestListenerAdvertiseHost covers the reason the option exists: a
// listener bound to a wildcard address publishes 127.0.0.1, which no
// ACS on another host or in another container can reach.
func TestListenerAdvertiseHost(t *testing.T) {
	cases := []struct {
		name      string
		advertise string
		want      string // "" means "expect the bound port appended"
	}{
		{name: "bare host", advertise: "sim-1.example", want: ""},
		{name: "host and port", advertise: "sim-1.example:9999", want: "http://sim-1.example:9999/cr"},
		{name: "bare ipv6", advertise: "2001:db8::1", want: ""},
		{name: "bracketed ipv6 and port", advertise: "[2001:db8::1]:9999", want: "http://[2001:db8::1]:9999/cr"},
	}
	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			ln, err := cr.NewListener(cr.ListenerOptions{
				BindAddr:      "127.0.0.1:0",
				AdvertiseHost: tc.advertise,
				Logger:        testLogger(),
			})
			if err != nil {
				t.Fatal(err)
			}
			if regErr := ln.Register(cr.Endpoint{Path: "/cr", OnRequest: func(context.Context) {}}); regErr != nil {
				t.Fatal(regErr)
			}
			if startErr := ln.Start(); startErr != nil {
				t.Fatal(startErr)
			}
			t.Cleanup(func() {
				ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
				defer cancel()
				_ = ln.Shutdown(ctx)
			})

			got := ln.URL("/cr")
			if tc.want != "" {
				if got != tc.want {
					t.Errorf("URL = %q, want %q", got, tc.want)
				}
				return
			}
			// Bare host: the bound port is kept, so assert the shape
			// rather than a port the OS chose.
			if !strings.HasPrefix(got, "http://") || !strings.HasSuffix(got, "/cr") {
				t.Fatalf("URL = %q", got)
			}
			authority := strings.TrimSuffix(strings.TrimPrefix(got, "http://"), "/cr")
			host, port, err := net.SplitHostPort(authority)
			if err != nil {
				t.Fatalf("authority %q: %v", authority, err)
			}
			if host != strings.Trim(tc.advertise, "[]") {
				t.Errorf("host = %q, want %q", host, tc.advertise)
			}
			if port == "" || port == "0" {
				t.Errorf("port = %q, want the bound port", port)
			}
		})
	}
}

// A silent endpoint takes the connection and says nothing, so the ACS
// is left to its own timeout and the device is never woken.
func TestSilentEndpointNeverAnswersAndNeverFires(t *testing.T) {
	t.Parallel()

	var fired atomic.Int32
	l := startListener(t, cr.Endpoint{Path: "/cr", OnRequest: func(context.Context) { fired.Add(1) }})
	if err := l.SetReachability("/cr", cr.Silent); err != nil {
		t.Fatalf("SetReachability: %v", err)
	}

	client := &http.Client{Timeout: 300 * time.Millisecond}
	resp, err := client.Get(l.URL("/cr"))
	if err == nil {
		_ = resp.Body.Close()
		t.Fatalf("got a response (%d), want the caller to time out", resp.StatusCode)
	}
	var netErr net.Error
	if !errors.As(err, &netErr) || !netErr.Timeout() {
		t.Fatalf("error = %v, want a timeout", err)
	}
	if fired.Load() != 0 {
		t.Fatal("OnRequest fired for a request the device never saw")
	}
}

// A refusing endpoint drops the connection with no HTTP response.
func TestRefusingEndpointClosesTheConnection(t *testing.T) {
	t.Parallel()

	var fired atomic.Int32
	l := startListener(t, cr.Endpoint{Path: "/cr", OnRequest: func(context.Context) { fired.Add(1) }})
	if err := l.SetReachability("/cr", cr.Refuse); err != nil {
		t.Fatalf("SetReachability: %v", err)
	}

	resp, err := (&http.Client{Timeout: 2 * time.Second}).Get(l.URL("/cr"))
	if err == nil {
		_ = resp.Body.Close()
		t.Fatalf("got a response (%d), want a closed connection", resp.StatusCode)
	}
	var netErr net.Error
	if errors.As(err, &netErr) && netErr.Timeout() {
		t.Fatalf("error = %v, want the connection closed, not a timeout", err)
	}
	if fired.Load() != 0 {
		t.Fatal("OnRequest fired for a refused request")
	}
}

// Reachability is a state of the path, so putting it back restores the
// endpoint exactly.
func TestAnswerRestoresTheEndpoint(t *testing.T) {
	t.Parallel()

	var fired atomic.Int32
	l := startListener(t, cr.Endpoint{Path: "/cr", OnRequest: func(context.Context) { fired.Add(1) }})
	if err := l.SetReachability("/cr", cr.Refuse); err != nil {
		t.Fatalf("SetReachability: %v", err)
	}
	if err := l.SetReachability("/cr", cr.Answer); err != nil {
		t.Fatalf("SetReachability: %v", err)
	}

	resp, err := http.Get(l.URL("/cr"))
	if err != nil {
		t.Fatalf("GET: %v", err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK || fired.Load() != 1 {
		t.Fatalf("status = %d, fired = %d; want 200 and one request", resp.StatusCode, fired.Load())
	}
}

func TestSetReachabilityOnAnUnknownPathFails(t *testing.T) {
	t.Parallel()

	l := startListener(t, cr.Endpoint{Path: "/cr", OnRequest: func(context.Context) {}})
	if err := l.SetReachability("/elsewhere", cr.Silent); err == nil {
		t.Fatal("want an error for a path with no endpoint")
	}
}
