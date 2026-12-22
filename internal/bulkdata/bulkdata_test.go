package bulkdata

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/ispx-limited/cpe-labs/internal/paramtree"
)

var t0 = time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)

// profileTree is a tree with one parameter and one enabled profile under
// root, with the profile leaves given on top of a JSON one on a minute.
func profileTree(t *testing.T, root string, leaves map[string]string) *paramtree.Tree {
	t.Helper()
	tree := paramtree.New()
	all := map[string]string{
		root + ".DeviceInfo.UpTime":                        "4242",
		root + ".DeviceInfo.ManufacturerOUI":               "00005E",
		root + ".BulkData.Profile.1.Enable":                "true",
		root + ".BulkData.Profile.1.EncodingType":          "JSON",
		root + ".BulkData.Profile.1.ReportingInterval":     "60",
		root + ".BulkData.Profile.1.Parameter.1.Reference": root + ".DeviceInfo.UpTime",
	}
	for k, v := range leaves {
		all[root+".BulkData.Profile.1."+k] = v
	}
	for k, v := range all {
		if err := tree.Mount(k, paramtree.NewLeaf(paramtree.Value{Type: paramtree.TypeString, Raw: v, Writable: true})); err != nil {
			t.Fatal(err)
		}
	}
	return tree
}

// collector records the documents POSTed to it, refusing the first
// refuse of them.
type collector struct {
	mu     sync.Mutex
	refuse int
	posts  []*http.Request
	docs   []map[string][]map[string]any
}

func (c *collector) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.refuse > 0 {
		c.refuse--
		http.Error(w, "busy", http.StatusServiceUnavailable)
		return
	}
	var doc map[string][]map[string]any
	b, _ := io.ReadAll(r.Body)
	_ = json.Unmarshal(b, &doc)
	c.posts = append(c.posts, r)
	c.docs = append(c.docs, doc)
}

func (c *collector) times() []float64 {
	c.mu.Lock()
	defer c.mu.Unlock()
	var out []float64
	for _, d := range c.docs {
		for _, e := range d["Report"] {
			out = append(out, e["CollectionTime"].(float64))
		}
	}
	return out
}

func httpScheduler(tree *paramtree.Tree, srv *httptest.Server) *Scheduler {
	s := NewScheduler(tree, slog.New(slog.DiscardHandler))
	s.Handle(ProtocolHTTP, HTTPSender(srv.Client()))
	return s
}

// An enabled HTTP profile is POSTed to its URL on its interval, with its
// parameters, the report format header, Basic authentication and the
// device values its RequestURIParameter rows name in the query. TR-098
// devices keep the object under InternetGatewayDevice.
func TestHTTPProfilePostsTheReport(t *testing.T) {
	c := &collector{}
	srv := httptest.NewServer(c)
	defer srv.Close()
	tree := profileTree(t, "InternetGatewayDevice", map[string]string{
		"Protocol": "HTTP", "HTTP.URL": srv.URL, "HTTP.Username": "gw", "HTTP.Password": "secret",
		"JSONEncoding.ReportFormat":            "NameValuePair",
		"HTTP.RequestURIParameter.1.Name":      "oui",
		"HTTP.RequestURIParameter.1.Reference": "InternetGatewayDevice.DeviceInfo.ManufacturerOUI",
	})
	s := httpScheduler(tree, srv)
	s.Tick(t.Context(), t0)
	s.Tick(t.Context(), t0.Add(30*time.Second))
	if len(c.posts) != 0 {
		t.Fatal("a report before the interval was up")
	}
	s.Tick(t.Context(), t0.Add(60*time.Second))
	if len(c.posts) != 1 {
		t.Fatalf("%d posts on the interval, want 1", len(c.posts))
	}
	r := c.posts[0]
	u, p, _ := r.BasicAuth()
	if u != "gw" || p != "secret" || r.Header.Get("BBF-Report-Format") != "NameValuePair" || r.URL.Query().Get("oui") != "00005E" {
		t.Errorf("auth %q:%q, format %q, query %q", u, p, r.Header.Get("BBF-Report-Format"), r.URL.RawQuery)
	}
	if e := c.docs[0]["Report"]; len(e) != 1 || e[0]["InternetGatewayDevice.DeviceInfo.UpTime"] != "4242" {
		t.Errorf("report %v", c.docs[0])
	}
}

// A report the collector refuses is retained and sent with the next one,
// up to NumberOfRetainedFailedReports, oldest first.
func TestRefusedReportIsRetained(t *testing.T) {
	c := &collector{refuse: 3}
	srv := httptest.NewServer(c)
	defer srv.Close()
	tree := profileTree(t, "Device", map[string]string{"Protocol": "HTTP", "HTTP.URL": srv.URL, "NumberOfRetainedFailedReports": "2"})
	s := httpScheduler(tree, srv)
	for i := 0; i <= 4; i++ {
		s.Tick(t.Context(), t0.Add(time.Duration(i)*time.Minute))
	}
	got := c.times()
	want := []float64{float64(t0.Add(2 * time.Minute).Unix()), float64(t0.Add(3 * time.Minute).Unix()), float64(t0.Add(4 * time.Minute).Unix())}
	if len(c.posts) != 1 || len(got) != 3 || got[0] != want[0] || got[2] != want[2] {
		t.Errorf("%d posts carrying %v, want one carrying %v (the first failure lost)", len(c.posts), got, want)
	}
}

// A profile goes to the sender its Protocol names, and one with no sender
// on this device sends nothing until it names one that has.
func TestProfileGoesToItsProtocolsSender(t *testing.T) {
	tree := profileTree(t, "Device", map[string]string{"Protocol": "Streaming"})
	var sent []string
	s := NewScheduler(tree, slog.New(slog.DiscardHandler))
	s.Handle(ProtocolUSP, func(_ context.Context, p *Profile, _ []byte) error {
		sent = append(sent, p.Path)
		return nil
	})
	for i := 0; i <= 2; i++ {
		s.Tick(t.Context(), t0.Add(time.Duration(i)*time.Minute))
	}
	if len(sent) != 0 {
		t.Fatalf("a Streaming profile was sent over USP")
	}
	if err := tree.SetSystem("Device.BulkData.Profile.1.Protocol", ProtocolUSP); err != nil {
		t.Fatal(err)
	}
	s.Tick(t.Context(), t0.Add(3*time.Minute))
	s.Tick(t.Context(), t0.Add(4*time.Minute))
	if len(sent) != 1 || sent[0] != "Device.BulkData.Profile.1." {
		t.Errorf("sent %v after the switch, want the profile once", sent)
	}
}

func TestReadRefusesWhatCannotBeSent(t *testing.T) {
	for name, leaves := range map[string]map[string]string{
		"CSV":         {"Protocol": "HTTP", "HTTP.URL": "http://collector/", "EncodingType": "CSV"},
		"no interval": {"Protocol": "HTTP", "HTTP.URL": "http://collector/", "ReportingInterval": "0"},
		"no URL":      {"Protocol": "HTTP"},
	} {
		tree := profileTree(t, "Device", leaves)
		if p, err := Read(tree, "Device.BulkData.Profile.1."); p != nil || err == nil {
			t.Errorf("%s: Read = %v, %v, want an error", name, p, err)
		}
	}
	tree := profileTree(t, "Device", map[string]string{"Enable": "false"})
	if p, err := Read(tree, "Device.BulkData.Profile.1."); p != nil || err != nil {
		t.Errorf("disabled: Read = %v, %v, want nothing", p, err)
	}
}

func TestFirstDueFollowsTimeReference(t *testing.T) {
	ref := time.Date(2026, 1, 1, 0, 0, 30, 0, time.UTC)
	now := time.Date(2026, 8, 21, 12, 0, 10, 0, time.UTC)
	if got, want := FirstDue(now, &Profile{Interval: time.Minute, TimeRef: ref}), now.Add(20*time.Second); !got.Equal(want) {
		t.Errorf("FirstDue = %v, want the next boundary %v", got, want)
	}
	if got := FirstDue(now, &Profile{Interval: time.Minute}); !got.Equal(now.Add(time.Minute)) {
		t.Errorf("without a reference, FirstDue = %v, want one interval out", got)
	}
}

// History records a report each interval of the span and delivers them
// oldest first, in batches, each with its own collection time, and a batch
// the collector refuses is sent again rather than lost.
func TestHistoryDeliversTheSpan(t *testing.T) {
	c := &collector{refuse: 1}
	srv := httptest.NewServer(c)
	defer srv.Close()
	tree := profileTree(t, "Device", map[string]string{"Protocol": "HTTP", "HTTP.URL": srv.URL})
	h := NewHistory(tree)
	for s := 0; s <= 3600; s += 15 {
		h.Collect(t0.Add(time.Duration(s) * time.Second))
	}
	h.Send(t.Context(), httpScheduler(tree, srv), slog.New(slog.DiscardHandler))
	got := c.times()
	if len(got) != 61 || got[0] != float64(t0.Unix()) || got[60] != float64(t0.Add(time.Hour).Unix()) {
		t.Errorf("%d reports, %v", len(got), got)
	}
	if len(c.posts) != 3 {
		t.Errorf("%d posts, want 61 reports in batches of %d", len(c.posts), historyBatch)
	}
}

// History stops when ctx ends rather than retrying forever.
func TestHistoryStopsWithItsContext(t *testing.T) {
	tree := profileTree(t, "Device", map[string]string{"Protocol": ProtocolUSP})
	h := NewHistory(tree)
	h.Collect(t0)
	s := NewScheduler(tree, slog.New(slog.DiscardHandler))
	ctx, cancel := context.WithCancel(t.Context())
	s.Handle(ProtocolUSP, func(context.Context, *Profile, []byte) error {
		cancel()
		return errors.New("no subscription")
	})
	done := make(chan struct{})
	go func() { h.Send(ctx, s, slog.New(slog.DiscardHandler)); close(done) }()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("history kept retrying after its context ended")
	}
}
