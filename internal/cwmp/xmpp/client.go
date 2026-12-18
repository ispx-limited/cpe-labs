// Package xmpp is the CPE half of TR-069 Annex K: an XMPP client that
// holds a session open to a server so the ACS can ask for a connection
// request over it, which reaches a device no HTTP request can.
//
// The client reads one XMPP.Connection instance, the one
// ManagementServer.ConnReqXMPPConnection names, and does nothing until
// that connection is enabled with a username and a domain. It then logs
// in, binds its resource, reports its Jabber ID in the instance and in
// ManagementServer.ConnReqJabberID, and answers the connection request
// IQ (urn:broadband-forum-org:cwmp:xmppConnReq-1-0) after checking the
// connection request credential it carries, exactly as the HTTP
// listener checks a digest.
//
// It speaks the subset a CPE needs: one client stream (RFC 6120),
// STARTTLS when the server offers it, SASL PLAIN, resource binding, and
// answers to XEP-0199 pings. A stream that ends is reopened after a
// delay.
package xmpp

import (
	"bufio"
	"context"
	"crypto/tls"
	"encoding/base64"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/ispx-limited/cpe-labs/internal/paramtree"
)

const (
	nsStreams = "http://etherx.jabber.org/streams"
	nsTLS     = "urn:ietf:params:xml:ns:xmpp-tls"
	nsSASL    = "urn:ietf:params:xml:ns:xmpp-sasl"
	nsBind    = "urn:ietf:params:xml:ns:xmpp-bind"
	nsStanzas = "urn:ietf:params:xml:ns:xmpp-stanzas"
	nsPing    = "urn:xmpp:ping"
	// ConnReqNS is the namespace of the Annex K connection request.
	ConnReqNS = "urn:broadband-forum-org:cwmp:xmppConnReq-1-0"
)

// Paths are the leaves the client reads and writes.
type Paths struct {
	// ConnReqConnection names the XMPP.Connection instance the
	// connection request uses; ConnReqJabberID is written by the client;
	// AllowedJabberIDs limits who may ask.
	ConnReqConnection, ConnReqJabberID, AllowedJabberIDs string
	// ConnectionTable is the table the reference resolves under, with
	// its trailing dot ("Device.XMPP.Connection.").
	ConnectionTable string
	// CRUsername and CRPassword are the connection request credential a
	// request is validated against.
	CRUsername, CRPassword string
}

// Options configures a Client.
type Options struct {
	Tree  *paramtree.Tree
	Paths Paths
	// OnConnectionRequest is called for each valid connection request,
	// on the client's goroutine; start a session elsewhere.
	OnConnectionRequest func()
	Logger              *slog.Logger
	// Port is the server port. Zero means 5222.
	Port int
	// TLSConfig is used for STARTTLS. Nil accepts whatever certificate
	// the server presents, which is right for a lab and wrong anywhere
	// else.
	TLSConfig *tls.Config
	// RetryDelay is how long a failed or ended stream waits before the
	// next attempt. Zero means five seconds.
	RetryDelay time.Duration
}

// Client is one CPE's XMPP client.
type Client struct {
	opts Options

	mu       sync.Mutex
	ctx      context.Context
	cancel   context.CancelFunc
	running  bool
	settings settings
}

// settings is what the loop was started with; a change restarts it.
type settings struct {
	instance string // the Connection instance, with its trailing dot
	enabled  bool
	username string
	password string
	domain   string
	resource string
}

// New returns a client that does nothing until Start.
func New(opts Options) *Client {
	if opts.Logger == nil {
		opts.Logger = slog.Default()
	}
	if opts.Port == 0 {
		opts.Port = 5222
	}
	if opts.RetryDelay == 0 {
		opts.RetryDelay = 5 * time.Second
	}
	return &Client{opts: opts}
}

// ErrNotModelled is returned by Detect when the profile has no XMPP
// connection table under either root.
var ErrNotModelled = errors.New("xmpp: the profile models no XMPP connection for connection requests")

// Detect finds the root the profile models Annex K under.
func Detect(tree *paramtree.Tree) (Paths, error) {
	for _, root := range []string{"Device.", "InternetGatewayDevice."} {
		p := Paths{
			ConnReqConnection: root + "ManagementServer.ConnReqXMPPConnection",
			ConnReqJabberID:   root + "ManagementServer.ConnReqJabberID",
			AllowedJabberIDs:  root + "ManagementServer.ConnReqAllowedJabberIDs",
			ConnectionTable:   root + "XMPP.Connection.",
			CRUsername:        root + "ManagementServer.ConnectionRequestUsername",
			CRPassword:        root + "ManagementServer.ConnectionRequestPassword",
		}
		if _, err := tree.Get(p.ConnReqConnection); err != nil {
			continue
		}
		if _, err := tree.Get(p.ConnectionTable + "1.Username"); err != nil {
			continue
		}
		if _, err := tree.Get(p.ConnReqJabberID); err != nil {
			return Paths{}, fmt.Errorf("xmpp: %s is modelled but %s is not", p.ConnReqConnection, p.ConnReqJabberID)
		}
		return p, nil
	}
	return Paths{}, ErrNotModelled
}

// Start observes the tree and runs the session whenever the referenced
// connection is enabled. It returns the function that stops everything.
func (c *Client) Start(ctx context.Context) (stop func()) {
	c.mu.Lock()
	c.ctx = ctx
	c.mu.Unlock()
	unobserve := c.opts.Tree.Observe(func(ch paramtree.Change) {
		if ch.Kind == paramtree.ChangeValue && c.watches(ch.Path) {
			go c.reconcile()
		}
	})
	c.reconcile()
	return func() {
		unobserve()
		c.mu.Lock()
		if c.cancel != nil {
			c.cancel()
		}
		c.mu.Unlock()
	}
}

// watches reports whether a change to path changes what the session
// runs on. The client's own writes (JabberID, Status) do not.
func (c *Client) watches(path string) bool {
	if path == c.opts.Paths.ConnReqConnection {
		return true
	}
	if !strings.HasPrefix(path, c.opts.Paths.ConnectionTable) {
		return false
	}
	switch path[strings.LastIndex(path, ".")+1:] {
	case "Enable", "Username", "Password", "Domain", "Resource":
		return true
	}
	return false
}

// Wrote tells the client the ACS wrote path. A SetParameterValues does
// not go through the tree's observers, so the session calls this for
// every parameter one changed.
func (c *Client) Wrote(path string) {
	if c.watches(path) {
		go c.reconcile()
	}
}

func (c *Client) read(path string) string {
	v, err := c.opts.Tree.Get(path)
	if err != nil {
		return ""
	}
	return v.Raw
}

func (c *Client) write(path, raw string) {
	if _, err := c.opts.Tree.Get(path); err != nil {
		return
	}
	if err := c.opts.Tree.SetSystem(path, raw); err != nil {
		c.opts.Logger.Warn("xmpp: write "+path, "err", err.Error())
	}
}

func isTrue(v string) bool {
	v = strings.TrimSpace(v)
	return strings.EqualFold(v, "true") || v == "1"
}

func (c *Client) current() settings {
	ref := strings.TrimSpace(c.read(c.opts.Paths.ConnReqConnection))
	if ref == "" || !strings.HasPrefix(ref+".", c.opts.Paths.ConnectionTable) {
		return settings{}
	}
	inst := strings.TrimSuffix(ref, ".") + "."
	resource := c.read(inst + "Resource")
	if resource == "" {
		resource = "cpe"
	}
	return settings{
		instance: inst,
		enabled:  isTrue(c.read(inst + "Enable")),
		username: c.read(inst + "Username"),
		password: c.read(inst + "Password"),
		domain:   strings.TrimSpace(c.read(inst + "Domain")),
		resource: resource,
	}
}

// reconcile starts, restarts or stops the session to match the tree.
func (c *Client) reconcile() {
	want := c.current()
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.ctx == nil {
		return
	}
	if c.running && want == c.settings {
		return
	}
	if c.cancel != nil {
		c.cancel()
		c.cancel = nil
		c.running = false
	}
	if !want.enabled || want.username == "" || want.domain == "" {
		return
	}
	loopCtx, cancel := context.WithCancel(c.ctx)
	c.cancel = cancel
	c.running = true
	c.settings = want
	go c.loop(loopCtx, want)
}

// loop keeps one session up until the context ends.
func (c *Client) loop(ctx context.Context, s settings) {
	log := c.opts.Logger.With("xmpp_domain", s.domain, "xmpp_user", s.username)
	for {
		err := c.session(ctx, s, log)
		c.write(s.instance+"Status", "Disabled")
		c.write(c.opts.Paths.ConnReqJabberID, "")
		if ctx.Err() != nil {
			return
		}
		log.Warn("xmpp session ended", "err", fmt.Sprint(err), "retry_in", c.opts.RetryDelay.String())
		select {
		case <-ctx.Done():
			return
		case <-time.After(c.opts.RetryDelay):
		}
	}
}

// stream is one XML stream over a connection.
type stream struct {
	conn net.Conn
	dec  *xml.Decoder
}

func newStream(conn net.Conn) *stream {
	return &stream{conn: conn, dec: xml.NewDecoder(bufio.NewReader(conn))}
}

func (st *stream) send(s string) error {
	_, err := io.WriteString(st.conn, s)
	return err
}

// open sends the stream header and reads the server's header and its
// features, returning the names of the feature elements offered.
func (st *stream) open(domain string) (map[string]bool, error) {
	header := `<?xml version='1.0'?><stream:stream to='` + xmlEscape(domain) +
		`' version='1.0' xmlns='jabber:client' xmlns:stream='` + nsStreams + `'>`
	if err := st.send(header); err != nil {
		return nil, err
	}
	start, err := st.nextStart()
	if err != nil {
		return nil, err
	}
	if start.Name.Local != "stream" {
		return nil, fmt.Errorf("expected a stream header, got <%s>", start.Name.Local)
	}
	start, err = st.nextStart()
	if err != nil {
		return nil, err
	}
	if start.Name.Local == "error" {
		var el element
		_ = st.dec.DecodeElement(&el, &start)
		return nil, fmt.Errorf("stream error: %s", el.firstChild())
	}
	if start.Name.Local != "features" {
		return nil, fmt.Errorf("expected stream features, got <%s>", start.Name.Local)
	}
	var feats element
	if err := st.dec.DecodeElement(&feats, &start); err != nil {
		return nil, err
	}
	offered := map[string]bool{}
	for _, child := range feats.children() {
		offered[child.XMLName.Local] = true
		if child.XMLName.Local == "starttls" && strings.Contains(child.Inner, "required") {
			offered["starttls-required"] = true
		}
		if child.XMLName.Local == "mechanisms" && strings.Contains(child.Inner, ">PLAIN<") {
			offered["PLAIN"] = true
		}
	}
	return offered, nil
}

func (st *stream) nextStart() (xml.StartElement, error) {
	for {
		tok, err := st.dec.Token()
		if err != nil {
			return xml.StartElement{}, err
		}
		if start, ok := tok.(xml.StartElement); ok {
			return start, nil
		}
		if end, ok := tok.(xml.EndElement); ok && end.Name.Local == "stream" {
			return xml.StartElement{}, io.EOF
		}
	}
}

func (st *stream) next() (*element, error) {
	start, err := st.nextStart()
	if err != nil {
		return nil, err
	}
	var el element
	if err := st.dec.DecodeElement(&el, &start); err != nil {
		return nil, err
	}
	return &el, nil
}

// element is any stanza, kept loosely: the client reads a handful of
// attributes and looks for a child by name.
type element struct {
	XMLName xml.Name
	Attrs   []xml.Attr `xml:",any,attr"`
	Inner   string     `xml:",innerxml"`
}

func (e *element) attr(name string) string {
	for _, a := range e.Attrs {
		if a.Name.Local == name {
			return a.Value
		}
	}
	return ""
}

func (e *element) children() []element {
	var wrap struct {
		Children []element `xml:",any"`
	}
	_ = xml.Unmarshal([]byte("<x>"+e.Inner+"</x>"), &wrap)
	return wrap.Children
}

func (e *element) child(space, local string) *element {
	for _, c := range e.children() {
		if c.XMLName.Local == local && (space == "" || c.XMLName.Space == space) {
			return &c
		}
	}
	return nil
}

func (e *element) firstChild() string {
	if cs := e.children(); len(cs) > 0 {
		return cs[0].XMLName.Local
	}
	return "unknown"
}

func (e *element) text() string {
	var s string
	_ = xml.Unmarshal([]byte("<x>"+e.Inner+"</x>"), &s)
	return s
}

func xmlEscape(s string) string {
	var b strings.Builder
	_ = xml.EscapeText(&b, []byte(s))
	return b.String()
}

// session runs one login and serves requests until the stream ends.
func (c *Client) session(ctx context.Context, s settings, log *slog.Logger) error {
	addr := net.JoinHostPort(s.domain, strconv.Itoa(c.opts.Port))
	var d net.Dialer
	conn, err := d.DialContext(ctx, "tcp", addr)
	if err != nil {
		return fmt.Errorf("dial %s: %w", addr, err)
	}
	defer func() { _ = conn.Close() }()
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer stop()

	st := newStream(conn)
	offered, err := st.open(s.domain)
	if err != nil {
		return err
	}
	if offered["starttls"] {
		if err = st.send(`<starttls xmlns='` + nsTLS + `'/>`); err != nil {
			return err
		}
		proceed, perr := st.next()
		if perr != nil {
			return perr
		}
		if proceed.XMLName.Local != "proceed" {
			return fmt.Errorf("starttls refused: <%s>", proceed.XMLName.Local)
		}
		cfg := c.opts.TLSConfig
		if cfg == nil {
			cfg = &tls.Config{InsecureSkipVerify: true, ServerName: s.domain} //nolint:gosec // a lab simulator, see Options.TLSConfig
		}
		tconn := tls.Client(conn, cfg)
		if err = tconn.HandshakeContext(ctx); err != nil {
			return fmt.Errorf("tls: %w", err)
		}
		st = newStream(tconn)
		if offered, err = st.open(s.domain); err != nil {
			return err
		}
	}
	if !offered["PLAIN"] {
		return errors.New("the server offers no SASL mechanism this client speaks (PLAIN)")
	}
	token := base64.StdEncoding.EncodeToString([]byte("\x00" + s.username + "\x00" + s.password))
	if err = st.send(`<auth xmlns='` + nsSASL + `' mechanism='PLAIN'>` + token + `</auth>`); err != nil {
		return err
	}
	el, err := st.next()
	if err != nil {
		return err
	}
	if el.XMLName.Local != "success" {
		return fmt.Errorf("login refused: %s", el.firstChild())
	}
	st = newStream(st.conn)
	if _, err = st.open(s.domain); err != nil {
		return err
	}
	bind := `<iq type='set' id='bind1'><bind xmlns='` + nsBind + `'><resource>` + xmlEscape(s.resource) + `</resource></bind></iq>`
	if err = st.send(bind); err != nil {
		return err
	}
	if el, err = st.next(); err != nil {
		return err
	}
	if el.attr("type") != "result" {
		return fmt.Errorf("resource binding refused: %s", el.firstChild())
	}
	jid := s.username + "@" + s.domain + "/" + s.resource
	if b := el.child(nsBind, "bind"); b != nil {
		if j := b.child("", "jid"); j != nil && j.text() != "" {
			jid = j.text()
		}
	}
	c.write(s.instance+"JabberID", jid)
	c.write(s.instance+"Status", "Enabled")
	c.write(c.opts.Paths.ConnReqJabberID, jid)
	log.Info("xmpp session bound", "jid", jid)

	for {
		el, err := st.next()
		if err != nil {
			return err
		}
		if el.XMLName.Local != "iq" || el.attr("type") != "get" {
			continue
		}
		if err := st.send(c.answer(el, log)); err != nil {
			return err
		}
	}
}

// answer builds the reply to one IQ get: a ping, a connection request,
// or anything else, which is refused as not implemented.
func (c *Client) answer(el *element, log *slog.Logger) string {
	id, from := el.attr("id"), el.attr("from")
	reply := func(typ, body string) string {
		to := ""
		if from != "" {
			to = ` to='` + xmlEscape(from) + `'`
		}
		return `<iq type='` + typ + `' id='` + xmlEscape(id) + `'` + to + `>` + body + `</iq>`
	}
	refuse := func(kind, condition string) string {
		return reply("error", `<error type='`+kind+`'><`+condition+` xmlns='`+nsStanzas+`'/></error>`)
	}
	if el.child(nsPing, "ping") != nil {
		return reply("result", "")
	}
	req := el.child(ConnReqNS, "connectionRequest")
	if req == nil {
		return refuse("cancel", "feature-not-implemented")
	}
	if allowed := strings.TrimSpace(c.read(c.opts.Paths.AllowedJabberIDs)); allowed != "" && !jidAllowed(allowed, from) {
		log.Warn("xmpp connection request from a Jabber ID that is not allowed", "from", from)
		return refuse("cancel", "service-unavailable")
	}
	var username, password string
	if u := req.child("", "username"); u != nil {
		username = u.text()
	}
	if p := req.child("", "password"); p != nil {
		password = p.text()
	}
	if username != c.read(c.opts.Paths.CRUsername) || password != c.read(c.opts.Paths.CRPassword) {
		log.Warn("xmpp connection request with the wrong credential", "from", from)
		return refuse("auth", "not-authorized")
	}
	if c.opts.OnConnectionRequest != nil {
		c.opts.OnConnectionRequest()
	}
	return reply("result", "")
}

// jidAllowed applies ConnReqAllowedJabberIDs: a comma-separated list in
// which an entry without a resource matches every resource of that
// account.
func jidAllowed(list, from string) bool {
	bare := from
	if i := strings.Index(from, "/"); i >= 0 {
		bare = from[:i]
	}
	for _, entry := range strings.Split(list, ",") {
		entry = strings.TrimSpace(entry)
		if entry == "" {
			continue
		}
		if entry == from || (!strings.Contains(entry, "/") && entry == bare) {
			return true
		}
	}
	return false
}
