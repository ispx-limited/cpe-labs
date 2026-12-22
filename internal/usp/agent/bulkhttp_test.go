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
