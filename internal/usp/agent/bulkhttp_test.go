package agent

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/ispx-limited/cpe-labs/internal/paramtree"
)

// An enabled HTTP profile is POSTed to its URL on its interval, with its
// parameters, the report format header, Basic authentication and the
// device values its RequestURIParameter rows name in the query.
func TestHTTPBulkDataPostsTheReport(t *testing.T) {
	type got struct {
		user, pass, format, oui string
		body                    map[string][]map[string]any
	}
	reports := make(chan got, 4)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		u, p, _ := r.BasicAuth()
		b, _ := io.ReadAll(r.Body)
		g := got{user: u, pass: p, format: r.Header.Get("BBF-Report-Format"), oui: r.URL.Query().Get("oui")}
		_ = json.Unmarshal(b, &g.body)
		reports <- g
	}))
	defer srv.Close()

	tree := paramtree.New()
	leaf := func(path, v string) {
		t.Helper()
		if err := tree.Mount(path, paramtree.NewLeaf(paramtree.Value{Type: paramtree.TypeString, Raw: v, Writable: true})); err != nil {
			t.Fatal(err)
		}
	}
	leaf("Device.DeviceInfo.UpTime", "4242")
	leaf("Device.DeviceInfo.ManufacturerOUI", "00005E")
	pr := "Device.BulkData.Profile.1."
	for k, v := range map[string]string{
		"Enable": "true", "Protocol": "HTTP", "EncodingType": "JSON", "ReportingInterval": "60",
		"HTTP.URL": srv.URL, "HTTP.Username": "gw", "HTTP.Password": "secret",
		"JSONEncoding.ReportFormat": "NameValuePair", "JSONEncoding.ReportTimestamp": "Unix-Epoch",
		"Parameter.1.Reference":                "Device.DeviceInfo.UpTime",
		"HTTP.RequestURIParameter.1.Name":      "oui",
		"HTTP.RequestURIParameter.1.Reference": "Device.DeviceInfo.ManufacturerOUI",
	} {
		leaf(pr+k, v)
	}

	h := &httpBulkData{tree: tree, log: slog.New(slog.DiscardHandler), client: srv.Client(), due: map[string]time.Time{}}
	t0 := time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)
	h.tick(t.Context(), t0)
	h.tick(t.Context(), t0.Add(30*time.Second))
	select {
	case <-reports:
		t.Fatal("a report before the interval was up")
	default:
	}
	h.tick(t.Context(), t0.Add(60*time.Second))
	select {
	case g := <-reports:
		if g.user != "gw" || g.pass != "secret" || g.format != "NameValuePair" || g.oui != "00005E" {
			t.Errorf("auth %q:%q, format %q, oui %q", g.user, g.pass, g.format, g.oui)
		}
		if len(g.body["Report"]) != 1 || g.body["Report"][0]["Device.DeviceInfo.UpTime"] != "4242" {
			t.Errorf("report %v", g.body)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("no report on the interval")
	}
}

// History records a report each interval of the span and delivers them
// oldest first, in batches, each with its own collection time.
func TestBulkHistoryDeliversTheSpan(t *testing.T) {
	var times []float64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string][]map[string]any
		b, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(b, &body)
		for _, e := range body["Report"] {
			times = append(times, e["CollectionTime"].(float64))
		}
	}))
	defer srv.Close()
	tree := paramtree.New()
	for k, v := range map[string]string{
		"Device.DeviceInfo.UpTime": "1", "Device.BulkData.Profile.1.Enable": "true", "Device.BulkData.Profile.1.Protocol": "HTTP",
		"Device.BulkData.Profile.1.EncodingType": "JSON", "Device.BulkData.Profile.1.ReportingInterval": "60",
		"Device.BulkData.Profile.1.HTTP.URL": srv.URL, "Device.BulkData.Profile.1.Parameter.1.Reference": "Device.DeviceInfo.UpTime",
	} {
		if err := tree.Mount(k, paramtree.NewLeaf(paramtree.Value{Type: paramtree.TypeString, Raw: v, Writable: true})); err != nil {
			t.Fatal(err)
		}
	}
	h := NewBulkHistory(tree)
	t0 := time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)
	for s := 0; s <= 3600; s += 15 {
		h.Collect(t0.Add(time.Duration(s) * time.Second))
	}
	h.Send(t.Context(), slog.New(slog.DiscardHandler))
	if len(times) != 61 || times[0] != float64(t0.Unix()) || times[60] != float64(t0.Add(time.Hour).Unix()) {
		t.Errorf("%d reports, %v to %v", len(times), times[0], times[len(times)-1])
	}
}

// A batch of history the collector refuses is sent again, not lost.
func TestBulkHistoryRetriesARefusedBatch(t *testing.T) {
	calls := 0
	var times []float64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if calls == 1 {
			http.Error(w, "busy", http.StatusServiceUnavailable)
			return
		}
		var body map[string][]map[string]any
		b, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(b, &body)
		for _, e := range body["Report"] {
			times = append(times, e["CollectionTime"].(float64))
		}
	}))
	defer srv.Close()
	tree := paramtree.New()
	for k, v := range map[string]string{
		"Device.DeviceInfo.UpTime": "1", "Device.BulkData.Profile.1.Enable": "true", "Device.BulkData.Profile.1.Protocol": "HTTP",
		"Device.BulkData.Profile.1.EncodingType": "JSON", "Device.BulkData.Profile.1.ReportingInterval": "60",
		"Device.BulkData.Profile.1.HTTP.URL": srv.URL, "Device.BulkData.Profile.1.Parameter.1.Reference": "Device.DeviceInfo.UpTime",
	} {
		if err := tree.Mount(k, paramtree.NewLeaf(paramtree.Value{Type: paramtree.TypeString, Raw: v, Writable: true})); err != nil {
			t.Fatal(err)
		}
	}
	h := NewBulkHistory(tree)
	t0 := time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)
	for s := 0; s <= 600; s += 60 {
		h.Collect(t0.Add(time.Duration(s) * time.Second))
	}
	h.Send(t.Context(), slog.New(slog.DiscardHandler))
	if calls != 2 || len(times) != 11 {
		t.Errorf("%d posts, %d reports delivered", calls, len(times))
	}
}
