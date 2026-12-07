package uds

import (
	"bufio"
	"context"
	"net"
	"path/filepath"
	"testing"
	"time"

	"google.golang.org/protobuf/proto"

	"github.com/ispx-limited/cpe-labs/internal/usp/codec/usp_record"
)

// broker accepts connections on a socket, handshakes as "broker::1",
// and hands each connection's received TLVs to the test.
type broker struct {
	ln    net.Listener
	conns chan net.Conn
	tlvs  chan tlv
}

func newBroker(t *testing.T) (*broker, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "broker.sock")
	ln, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	b := &broker{ln: ln, conns: make(chan net.Conn, 4), tlvs: make(chan tlv, 16)}
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			if err := writeFrame(c, tlvHandshake, []byte("broker::1")); err != nil {
				return
			}
			b.conns <- c
			go func() {
				rd := bufio.NewReader(c)
				for {
					got, err := readFrame(rd)
					if err != nil {
						return
					}
					for _, x := range got {
						b.tlvs <- x
					}
				}
			}()
		}
	}()
	t.Cleanup(func() { _ = ln.Close() })
	return b, path
}

func (b *broker) next(t *testing.T) tlv {
	t.Helper()
	select {
	case x := <-b.tlvs:
		return x
	case <-time.After(5 * time.Second):
		t.Fatal("broker received nothing")
		return tlv{}
	}
}

func TestClientHandshakesConnectsAndCarriesRecords(t *testing.T) {
	b, path := newBroker(t)
	c, err := New(Config{SocketPath: path, EndpointID: "proto::app", Retry: 50 * time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	connected := make(chan string, 4)
	received := make(chan []byte, 4)
	c.OnConnect(func(peer string) { connected <- peer })
	c.OnRecord(func(p []byte) { received <- p })
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := c.Connect(ctx); err != nil {
		t.Fatal(err)
	}
	defer c.Disconnect()

	if hs := b.next(t); hs.typ != tlvHandshake || string(hs.value) != "proto::app" {
		t.Fatalf("handshake = %d %q", hs.typ, hs.value)
	}
	connect := b.next(t)
	var rec usp_record.Record
	if connect.typ != tlvRecord || proto.Unmarshal(connect.value, &rec) != nil || rec.GetUdsConnect() == nil || rec.GetToId() != "broker::1" {
		t.Fatalf("connect record = %d %v", connect.typ, &rec)
	}
	if peer := <-connected; peer != "broker::1" || c.PeerEndpointID() != "broker::1" {
		t.Fatalf("peer = %q", peer)
	}

	if err := c.Publish([]byte("out")); err != nil {
		t.Fatal(err)
	}
	if got := b.next(t); got.typ != tlvRecord || string(got.value) != "out" {
		t.Fatalf("published = %d %q", got.typ, got.value)
	}
	conn := <-b.conns
	if err := writeFrame(conn, tlvRecord, []byte("in")); err != nil {
		t.Fatal(err)
	}
	select {
	case p := <-received:
		if string(p) != "in" {
			t.Fatalf("received %q", p)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("record not delivered")
	}

	// The Broker goes away and comes back on the same socket: the client
	// redials and reports the new connection, which is when a Service
	// registers again.
	_ = conn.Close()
	select {
	case peer := <-connected:
		if peer != "broker::1" {
			t.Fatalf("reconnect peer = %q", peer)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("no reconnect")
	}
}

func TestReadFrameRefusesWhatIsNotAFrame(t *testing.T) {
	for name, raw := range map[string][]byte{
		"no sync":   []byte("XXXX\x00\x00\x00\x00"),
		"too large": append([]byte("_USP"), 0x7f, 0xff, 0xff, 0xff),
		"tlv past":  append(append([]byte("_USP"), 0, 0, 0, 6), 3, 0, 0, 0, 9, 'x'),
	} {
		if _, err := readFrame(bufio.NewReader(bytesReader(raw))); err == nil {
			t.Errorf("%s: want an error", name)
		}
	}
}

type byteReader struct{ b []byte }

func bytesReader(b []byte) *byteReader { return &byteReader{b: b} }

func (r *byteReader) Read(p []byte) (int, error) {
	if len(r.b) == 0 {
		return 0, net.ErrClosed
	}
	n := copy(p, r.b)
	r.b = r.b[n:]
	return n, nil
}
