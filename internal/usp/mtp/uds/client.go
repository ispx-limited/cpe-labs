// Package uds is the TR-369 Unix Domain Socket MTP, as a USP Service
// uses it to reach the USP Broker on the same device.
//
// A frame is the four sync bytes "_USP", a 4-byte big-endian length,
// then that many bytes of TLVs: 1-byte type, 4-byte big-endian length,
// value. Each side opens with a Handshake TLV carrying its endpoint id;
// after that, USP Records travel one per frame in a UspRecord TLV. The
// client learns the Broker's endpoint id from its Handshake, which is
// where the records it sends are addressed.
//
// A gateway restarts its USP Broker (a configuration change, a crash,
// the boot order racing the container), so the client redials and
// handshakes again for as long as it runs, and tells its owner each
// time, because a USP Service has to register again on a new
// connection.
package uds

import (
	"bufio"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"sync"
	"time"

	"google.golang.org/protobuf/proto"

	"github.com/ispx-limited/cpe-labs/internal/usp/codec"
	"github.com/ispx-limited/cpe-labs/internal/usp/codec/usp_record"
)

// TLV types (TR-369 R-UDS).
const (
	tlvHandshake = 1
	tlvError     = 2
	tlvRecord    = 3
)

var syncBytes = [4]byte{'_', 'U', 'S', 'P'}

// maxFrame bounds what one frame may claim to carry, so a corrupt length
// cannot make the reader allocate without limit.
const maxFrame = 16 << 20

// Config wires one client to one socket.
type Config struct {
	// SocketPath is the Broker's socket. A USP Service registers its
	// data model on the Broker's Controller socket.
	SocketPath string
	// EndpointID is this endpoint's id, sent in the Handshake.
	EndpointID string
	// Retry is the wait between connection attempts. Defaults to 2s.
	Retry  time.Duration
	Logger *slog.Logger
}

// Client is one UDS connection to a Broker, redialled when it drops.
type Client struct {
	cfg Config
	log *slog.Logger

	onRecord  func([]byte)
	onConnect func(peer string)

	mu   sync.Mutex
	conn net.Conn
	peer string

	cancel context.CancelFunc
	done   chan struct{}
}

// New validates cfg.
func New(cfg Config) (*Client, error) {
	if cfg.SocketPath == "" {
		return nil, errors.New("usp/mtp/uds: socket path is required")
	}
	if cfg.EndpointID == "" {
		return nil, errors.New("usp/mtp/uds: endpoint id is required")
	}
	if cfg.Retry <= 0 {
		cfg.Retry = 2 * time.Second
	}
	if cfg.Logger == nil {
		cfg.Logger = slog.Default()
	}
	return &Client{cfg: cfg, log: cfg.Logger.With("endpoint_id", cfg.EndpointID, "socket", cfg.SocketPath)}, nil
}

// OnRecord sets the handler for each inbound USP Record. Set it before
// Connect.
func (c *Client) OnRecord(fn func(payload []byte)) { c.onRecord = fn }

// OnConnect sets the handler called after every completed handshake,
// first connection and reconnections alike, with the Broker's endpoint
// id. Set it before Connect.
func (c *Client) OnConnect(fn func(peer string)) { c.onConnect = fn }

// PeerEndpointID is the Broker's endpoint id from the last handshake.
func (c *Client) PeerEndpointID() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.peer
}

// Connect dials until the first handshake completes or ctx ends, then
// keeps the connection up in the background until Disconnect.
func (c *Client) Connect(ctx context.Context) error {
	runCtx, cancel := context.WithCancel(ctx)
	c.cancel = cancel
	c.done = make(chan struct{})
	first := make(chan error, 1)
	go c.loop(runCtx, first)
	select {
	case err := <-first:
		return err
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (c *Client) loop(ctx context.Context, first chan<- error) {
	defer close(c.done)
	reported := false
	for ctx.Err() == nil {
		conn, rd, peer, err := c.dial(ctx)
		if err != nil {
			c.log.Info("usp/mtp/uds: broker not reachable, retrying", "err", err.Error())
			select {
			case <-time.After(c.cfg.Retry):
			case <-ctx.Done():
			}
			continue
		}
		c.mu.Lock()
		c.conn, c.peer = conn, peer
		c.mu.Unlock()
		c.log.Info("usp/mtp/uds: connected", "broker_endpoint_id", peer)
		if sendErr := c.sendConnectRecord(peer); sendErr != nil {
			c.log.Warn("usp/mtp/uds: connect record not sent", "err", sendErr.Error())
		}
		if !reported {
			first <- nil
			reported = true
		}
		if c.onConnect != nil {
			go c.onConnect(peer)
		}
		err = c.read(rd)
		c.mu.Lock()
		c.conn = nil
		c.mu.Unlock()
		_ = conn.Close()
		if ctx.Err() != nil {
			return
		}
		c.log.Warn("usp/mtp/uds: connection lost, redialling", "err", fmt.Sprint(err))
		select {
		case <-time.After(c.cfg.Retry):
		case <-ctx.Done():
		}
	}
}

// dial connects and completes both halves of the handshake.
func (c *Client) dial(ctx context.Context) (net.Conn, *bufio.Reader, string, error) {
	var d net.Dialer
	conn, err := d.DialContext(ctx, "unix", c.cfg.SocketPath)
	if err != nil {
		return nil, nil, "", err
	}
	if err = writeFrame(conn, tlvHandshake, []byte(c.cfg.EndpointID)); err != nil {
		_ = conn.Close()
		return nil, nil, "", fmt.Errorf("send handshake: %w", err)
	}
	_ = conn.SetReadDeadline(time.Now().Add(30 * time.Second))
	rd := bufio.NewReader(conn)
	tlvs, err := readFrame(rd)
	_ = conn.SetReadDeadline(time.Time{})
	if err != nil {
		_ = conn.Close()
		return nil, nil, "", fmt.Errorf("read handshake: %w", err)
	}
	for _, t := range tlvs {
		switch t.typ {
		case tlvHandshake:
			return conn, rd, string(t.value), nil
		case tlvError:
			_ = conn.Close()
			return nil, nil, "", fmt.Errorf("broker refused the handshake: %s", t.value)
		}
	}
	_ = conn.Close()
	return nil, nil, "", errors.New("first frame carried no handshake")
}

// sendConnectRecord announces the connection the way every TR-369 MTP
// does, with a connect record of this MTP's kind.
func (c *Client) sendConnectRecord(peer string) error {
	rec := &usp_record.Record{
		Version:         codec.RecordVersion,
		ToId:            peer,
		FromId:          c.cfg.EndpointID,
		PayloadSecurity: usp_record.Record_PLAINTEXT,
		RecordType:      &usp_record.Record_UdsConnect{UdsConnect: &usp_record.UDSConnectRecord{}},
	}
	b, err := proto.Marshal(rec)
	if err != nil {
		return err
	}
	return c.Publish(b)
}

func (c *Client) read(rd *bufio.Reader) error {
	for {
		tlvs, err := readFrame(rd)
		if err != nil {
			return err
		}
		for _, t := range tlvs {
			switch t.typ {
			case tlvRecord:
				if c.onRecord != nil {
					c.onRecord(t.value)
				}
			case tlvError:
				c.log.Warn("usp/mtp/uds: broker sent an error", "message", string(t.value))
			}
		}
	}
}

// Publish sends one USP Record.
func (c *Client) Publish(payload []byte) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.conn == nil {
		return errors.New("usp/mtp/uds: not connected")
	}
	return writeFrame(c.conn, tlvRecord, payload)
}

// Disconnect closes the connection and stops redialling.
func (c *Client) Disconnect() {
	if c.cancel == nil {
		return
	}
	c.cancel()
	c.mu.Lock()
	if c.conn != nil {
		_ = c.conn.Close()
	}
	c.mu.Unlock()
	<-c.done
}

type tlv struct {
	typ   byte
	value []byte
}

func writeFrame(w io.Writer, typ byte, value []byte) error {
	buf := make([]byte, 0, 8+5+len(value))
	buf = append(buf, syncBytes[:]...)
	buf = binary.BigEndian.AppendUint32(buf, uint32(5+len(value)))
	buf = append(buf, typ)
	buf = binary.BigEndian.AppendUint32(buf, uint32(len(value)))
	buf = append(buf, value...)
	_, err := w.Write(buf)
	return err
}

func readFrame(r io.Reader) ([]tlv, error) {
	var hdr [8]byte
	if _, err := io.ReadFull(r, hdr[:]); err != nil {
		return nil, err
	}
	if [4]byte(hdr[:4]) != syncBytes {
		return nil, fmt.Errorf("frame does not start with the sync bytes: % x", hdr[:4])
	}
	n := binary.BigEndian.Uint32(hdr[4:])
	if n > maxFrame {
		return nil, fmt.Errorf("frame claims %d bytes", n)
	}
	body := make([]byte, n)
	if _, err := io.ReadFull(r, body); err != nil {
		return nil, err
	}
	var out []tlv
	for len(body) > 0 {
		if len(body) < 5 {
			return nil, errors.New("truncated TLV header")
		}
		l := binary.BigEndian.Uint32(body[1:5])
		if uint32(len(body)-5) < l {
			return nil, errors.New("TLV runs past the frame")
		}
		out = append(out, tlv{typ: body[0], value: body[5 : 5+l]})
		body = body[5+l:]
	}
	return out, nil
}
