package agent

import (
	"context"
	"sync"
	"testing"

	"github.com/ispx-limited/cpe-labs/internal/usp/codec"
	"github.com/ispx-limited/cpe-labs/internal/usp/codec/usp"
)

// serviceTransport is a transport that reports its Broker, the way the
// UDS MTP does, and lets the test say when a handshake completes.
type serviceTransport struct {
	mu        sync.Mutex
	published [][]byte
	onConnect func(string)
	ready     chan struct{}
}

func (s *serviceTransport) Connect(context.Context) error { close(s.ready); return nil }
func (s *serviceTransport) OnRecord(func([]byte))         {}
func (s *serviceTransport) Disconnect()                   {}
func (s *serviceTransport) OnConnect(fn func(string))     { s.onConnect = fn }
func (s *serviceTransport) Publish(p []byte) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.published = append(s.published, p)
	return nil
}

func (s *serviceTransport) messages(t *testing.T) []*usp.Msg {
	t.Helper()
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []*usp.Msg
	for _, p := range s.published {
		rec, err := codec.DecodeRecord(p)
		if err != nil {
			t.Fatal(err)
		}
		if rec.GetToId() != "broker::1" {
			t.Fatalf("record addressed to %q, not the Broker", rec.GetToId())
		}
		msg, err := codec.DecodeMessage(rec)
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, msg)
	}
	return out
}

func TestAServiceRegistersWithTheBrokerOnEveryConnection(t *testing.T) {
	tr := &serviceTransport{ready: make(chan struct{})}
	r, err := NewRunner(Config{
		Identity:  Identity{EndpointID: "proto::app"},
		Tree:      subTree(t),
		Transport: tr,
		Register:  []string{"Device.X_EXAMPLE_App."},
	})
	if err != nil {
		t.Fatalf("NewRunner without a controller id: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() { _ = r.Run(ctx) }()
	<-tr.ready

	tr.onConnect("broker::1")
	tr.onConnect("broker::1")

	msgs := tr.messages(t)
	if len(msgs) != 2 {
		t.Fatalf("want one Register per connection and nothing else, got %d messages", len(msgs))
	}
	for _, m := range msgs {
		reg := m.GetBody().GetRequest().GetRegister()
		if reg == nil || len(reg.GetRegPaths()) != 1 || reg.GetRegPaths()[0].GetPath() != "Device.X_EXAMPLE_App." {
			t.Fatalf("not a Register of the paths: %v", m)
		}
	}
	if got := r.controllerID(); got != "broker::1" {
		t.Fatalf("controller = %q", got)
	}
}

func TestAServiceNeedsATransportThatReportsItsBroker(t *testing.T) {
	_, err := NewRunner(Config{
		Identity:  Identity{EndpointID: "proto::app"},
		Tree:      subTree(t),
		Transport: &captureTransport{},
		Register:  []string{"Device.X_EXAMPLE_App."},
	})
	if err == nil {
		t.Fatal("a Service on a transport with no Broker to name must be refused")
	}
}
