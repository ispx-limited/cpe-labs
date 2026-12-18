package xmpp

import (
	"bufio"
	"context"
	"encoding/base64"
	"encoding/xml"
	"fmt"
	"io"
	"log/slog"
	"net"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ispx-limited/cpe-labs/internal/paramtree"
)

const (
	root = "Device."
	conn = root + "XMPP.Connection.1."
	ms   = root + "ManagementServer."
)

func newTree(t *testing.T) *paramtree.Tree {
	t.Helper()
	tree := paramtree.New()
	str := func(raw string) paramtree.Value {
		return paramtree.Value{Type: paramtree.TypeString, Raw: raw, Writable: true}
	}
	for path, v := range map[string]paramtree.Value{
		conn + "Enable":                  {Type: paramtree.TypeBoolean, Raw: "false", Writable: true},
		conn + "Username":                str(""),
		conn + "Password":                str(""),
		conn + "Domain":                  str(""),
		conn + "Resource":                str(""),
		conn + "JabberID":                str(""),
		conn + "Status":                  str("Disabled"),
		ms + "ConnReqXMPPConnection":     str(""),
		ms + "ConnReqJabberID":           str(""),
		ms + "ConnReqAllowedJabberIDs":   str(""),
		ms + "ConnectionRequestUsername": str("cr-user"),
		ms + "ConnectionRequestPassword": str("cr-pass"),
	} {
		if err := tree.Mount(path, paramtree.NewLeaf(v)); err != nil {
			t.Fatalf("mount %s: %v", path, err)
		}
	}
	return tree
}

func get(t *testing.T, tree *paramtree.Tree, path string) string {
	t.Helper()
	v, err := tree.Get(path)
	if err != nil {
		t.Fatal(err)
	}
	return v.Raw
}

func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// fakeServer is the part of an XMPP server a CPE meets: a stream, SASL
// PLAIN, binding, and then whatever the test sends.
type fakeServer struct {
	ln       net.Listener
	password string
	sessions chan *serverSession
	logins   atomic.Int32
}

type serverSession struct {
	conn net.Conn
	dec  *xml.Decoder
}

func newFakeServer(t *testing.T, password string) *fakeServer {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	s := &fakeServer{ln: ln, password: password, sessions: make(chan *serverSession, 4)}
	t.Cleanup(func() { _ = ln.Close() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go s.serve(c)
		}
	}()
	return s
}

func (s *fakeServer) port() int { return s.ln.Addr().(*net.TCPAddr).Port }

func (ss *serverSession) nextStart() (xml.StartElement, error) {
	for {
		tok, err := ss.dec.Token()
		if err != nil {
			return xml.StartElement{}, err
		}
		if start, ok := tok.(xml.StartElement); ok {
			return start, nil
		}
	}
}

func (ss *serverSession) next() (*element, error) {
	start, err := ss.nextStart()
	if err != nil {
		return nil, err
	}
	var el element
	if err := ss.dec.DecodeElement(&el, &start); err != nil {
		return nil, err
	}
	return &el, nil
}

func (ss *serverSession) send(s string) { _, _ = io.WriteString(ss.conn, s) }

func (s *fakeServer) serve(c net.Conn) {
	ss := &serverSession{conn: c, dec: xml.NewDecoder(bufio.NewReader(c))}
	header := `<?xml version='1.0'?><stream:stream from='lab' id='s1' version='1.0' xmlns='jabber:client' xmlns:stream='` + nsStreams + `'>`
	if _, err := ss.nextStart(); err != nil {
		return
	}
	ss.send(header + `<stream:features><mechanisms xmlns='` + nsSASL + `'><mechanism>PLAIN</mechanism></mechanisms></stream:features>`)
	auth, err := ss.next()
	if err != nil {
		return
	}
	raw, _ := base64.StdEncoding.DecodeString(auth.text())
	parts := strings.Split(string(raw), "\x00")
	if len(parts) != 3 || parts[2] != s.password {
		ss.send(`<failure xmlns='` + nsSASL + `'><not-authorized/></failure>`)
		_ = c.Close()
		return
	}
	s.logins.Add(1)
	ss.send(`<success xmlns='` + nsSASL + `'/>`)
	ss.dec = xml.NewDecoder(bufio.NewReader(c))
	if _, err := ss.nextStart(); err != nil {
		return
	}
	ss.send(header + `<stream:features><bind xmlns='` + nsBind + `'/></stream:features>`)
	bind, err := ss.next()
	if err != nil {
		return
	}
	resource := "cpe"
	if b := bind.child(nsBind, "bind"); b != nil {
		if r := b.child("", "resource"); r != nil {
			resource = r.text()
		}
	}
	ss.send(fmt.Sprintf(`<iq type='result' id='%s'><bind xmlns='%s'><jid>%s@lab/%s</jid></bind></iq>`, bind.attr("id"), nsBind, parts[1], resource))
	s.sessions <- ss
}

// ask sends an IQ get and returns the device's reply.
func (ss *serverSession) ask(t *testing.T, id, from, body string) *element {
	t.Helper()
	ss.send(fmt.Sprintf(`<iq type='get' id='%s' from='%s'>%s</iq>`, id, from, body))
	_ = ss.conn.SetReadDeadline(time.Now().Add(3 * time.Second))
	el, err := ss.next()
	if err != nil {
		t.Fatalf("no reply to %s: %v", id, err)
	}
	return el
}

func connReq(username, password string) string {
	return fmt.Sprintf(`<connectionRequest xmlns='%s'><username>%s</username><password>%s</password></connectionRequest>`, ConnReqNS, username, password)
}

// enable writes the account the way an ACS does, then tells the client.
func enable(t *testing.T, tree *paramtree.Tree, c *Client, password string) {
	t.Helper()
	for path, raw := range map[string]string{
		conn + "Username":            "0000C5-SN1",
		conn + "Password":            password,
		conn + "Domain":              "127.0.0.1",
		conn + "Resource":            "cpe",
		ms + "ConnReqXMPPConnection": strings.TrimSuffix(conn, "."),
		conn + "Enable":              "true",
	} {
		if err := tree.SetSystem(path, raw); err != nil {
			t.Fatal(err)
		}
		c.Wrote(path)
	}
}

func startClient(t *testing.T, tree *paramtree.Tree, srv *fakeServer, onCR func()) *Client {
	t.Helper()
	paths, err := Detect(tree)
	if err != nil {
		t.Fatal(err)
	}
	c := New(Options{
		Tree: tree, Paths: paths, Port: srv.port(), OnConnectionRequest: onCR,
		Logger: slog.New(slog.NewTextHandler(io.Discard, nil)), RetryDelay: 20 * time.Millisecond,
	})
	t.Cleanup(c.Start(context.Background()))
	return c
}

// Enabling the connection logs in, binds, and reports the Jabber ID
// where the ACS reads it.
func TestEnablingTheConnectionLogsInAndReportsTheJabberID(t *testing.T) {
	tree := newTree(t)
	srv := newFakeServer(t, "xmpp-secret")
	c := startClient(t, tree, srv, nil)

	if srv.logins.Load() != 0 {
		t.Fatal("a disabled connection logged in")
	}
	enable(t, tree, c, "xmpp-secret")
	<-srv.sessions

	waitFor(t, "the Jabber ID", func() bool { return get(t, tree, ms+"ConnReqJabberID") != "" })
	if got := get(t, tree, ms+"ConnReqJabberID"); got != "0000C5-SN1@lab/cpe" {
		t.Errorf("ConnReqJabberID = %q, want the bound JID", got)
	}
	if got := get(t, tree, conn+"JabberID"); got != "0000C5-SN1@lab/cpe" {
		t.Errorf("JabberID = %q", got)
	}
	if got := get(t, tree, conn+"Status"); got != "Enabled" {
		t.Errorf("Status = %q, want Enabled", got)
	}
}

// A connection request carrying the right credential is answered and
// starts a session; the wrong one is refused and starts nothing.
func TestAConnectionRequestIsAuthenticated(t *testing.T) {
	tree := newTree(t)
	srv := newFakeServer(t, "xmpp-secret")
	var woken atomic.Int32
	c := startClient(t, tree, srv, func() { woken.Add(1) })
	enable(t, tree, c, "xmpp-secret")
	ss := <-srv.sessions

	bad := ss.ask(t, "q1", "acs@lab/herder", connReq("cr-user", "wrong"))
	if bad.attr("type") != "error" || !strings.Contains(bad.Inner, "not-authorized") {
		t.Fatalf("wrong credential answered %s %s", bad.attr("type"), bad.Inner)
	}
	if woken.Load() != 0 {
		t.Fatal("a refused request started a session")
	}

	good := ss.ask(t, "q2", "acs@lab/herder", connReq("cr-user", "cr-pass"))
	if good.attr("type") != "result" || good.attr("id") != "q2" || good.attr("to") != "acs@lab/herder" {
		t.Fatalf("right credential answered type=%s id=%s to=%s", good.attr("type"), good.attr("id"), good.attr("to"))
	}
	if woken.Load() != 1 {
		t.Fatalf("sessions started = %d, want 1", woken.Load())
	}
}

// ConnReqAllowedJabberIDs limits who may ask, by full or bare JID.
func TestOnlyAnAllowedJabberIDMayAsk(t *testing.T) {
	tree := newTree(t)
	if err := tree.SetSystem(ms+"ConnReqAllowedJabberIDs", "acs@lab"); err != nil {
		t.Fatal(err)
	}
	srv := newFakeServer(t, "xmpp-secret")
	var woken atomic.Int32
	c := startClient(t, tree, srv, func() { woken.Add(1) })
	enable(t, tree, c, "xmpp-secret")
	ss := <-srv.sessions

	stranger := ss.ask(t, "q1", "someone@elsewhere/x", connReq("cr-user", "cr-pass"))
	if stranger.attr("type") != "error" || woken.Load() != 0 {
		t.Fatalf("a stranger's request answered %s and started %d sessions", stranger.attr("type"), woken.Load())
	}
	acs := ss.ask(t, "q2", "acs@lab/herder", connReq("cr-user", "cr-pass"))
	if acs.attr("type") != "result" || woken.Load() != 1 {
		t.Fatalf("the ACS's request answered %s and started %d sessions", acs.attr("type"), woken.Load())
	}
}

// A server pings an idle session to see that it is alive.
func TestAPingIsAnswered(t *testing.T) {
	tree := newTree(t)
	srv := newFakeServer(t, "xmpp-secret")
	c := startClient(t, tree, srv, nil)
	enable(t, tree, c, "xmpp-secret")
	ss := <-srv.sessions

	pong := ss.ask(t, "p1", "lab", `<ping xmlns='`+nsPing+`'/>`)
	if pong.attr("type") != "result" || pong.attr("id") != "p1" {
		t.Fatalf("ping answered type=%s id=%s", pong.attr("type"), pong.attr("id"))
	}
}

// A wrong password is a login the server refuses: nothing is reported,
// and the client keeps trying, since the ACS may be about to fix it.
func TestARefusedLoginReportsNoJabberIDAndRetries(t *testing.T) {
	tree := newTree(t)
	srv := newFakeServer(t, "xmpp-secret")
	c := startClient(t, tree, srv, nil)
	enable(t, tree, c, "not-the-password")

	time.Sleep(100 * time.Millisecond)
	if got := get(t, tree, ms+"ConnReqJabberID"); got != "" {
		t.Fatalf("ConnReqJabberID = %q after a refused login", got)
	}
	if err := tree.SetSystem(conn+"Password", "xmpp-secret"); err != nil {
		t.Fatal(err)
	}
	c.Wrote(conn + "Password")
	<-srv.sessions
	waitFor(t, "the Jabber ID after the password was corrected", func() bool { return get(t, tree, ms+"ConnReqJabberID") != "" })
}

// Disabling the connection ends the session and takes the Jabber ID
// back, so the ACS stops asking over a session that is gone.
func TestDisablingTheConnectionEndsTheSession(t *testing.T) {
	tree := newTree(t)
	srv := newFakeServer(t, "xmpp-secret")
	c := startClient(t, tree, srv, nil)
	enable(t, tree, c, "xmpp-secret")
	<-srv.sessions
	waitFor(t, "the Jabber ID", func() bool { return get(t, tree, ms+"ConnReqJabberID") != "" })

	if err := tree.SetSystem(conn+"Enable", "false"); err != nil {
		t.Fatal(err)
	}
	c.Wrote(conn + "Enable")
	waitFor(t, "the Jabber ID to be withdrawn", func() bool { return get(t, tree, ms+"ConnReqJabberID") == "" })
	if got := get(t, tree, conn+"Status"); got != "Disabled" {
		t.Errorf("Status = %q, want Disabled", got)
	}
}

func TestDetectNeedsTheConnectionTable(t *testing.T) {
	if _, err := Detect(paramtree.New()); err != ErrNotModelled {
		t.Fatalf("Detect on an empty tree = %v, want ErrNotModelled", err)
	}
	if _, err := Detect(newTree(t)); err != nil {
		t.Fatalf("Detect: %v", err)
	}
}
