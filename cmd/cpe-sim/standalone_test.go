package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// A standalone fleet has no ACS and no controller: its HTTP Bulk Data
// profile posts the history and then live reports to the collector itself.
func TestStandaloneSendsBulkDataWithNoACS(t *testing.T) {
	got := make(chan int, 8)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct{ Report []map[string]any }
		b, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(b, &body)
		got <- len(body.Report)
	}))
	defer srv.Close()

	profile := filepath.Join(t.TempDir(), "profile.yaml")
	if err := os.WriteFile(profile, []byte(`deviceIdPaths:
  manufacturer: Device.DeviceInfo.Manufacturer
  oui:          Device.DeviceInfo.ManufacturerOUI
  productClass: Device.DeviceInfo.ProductClass
  serialNumber: Device.DeviceInfo.SerialNumber

parameters:
  - {path: Device.DeviceInfo.Manufacturer, value: "TestVendor"}
  - {path: Device.DeviceInfo.ManufacturerOUI, value: "AABBCC"}
  - {path: Device.DeviceInfo.ProductClass, value: "TestModel"}
  - {path: Device.DeviceInfo.SerialNumber, value: "TEST-1"}
  - path: Device.DeviceInfo.UpTime
    type: xsd:unsignedInt
    value: "0"
    writable: true
    generator: {type: uptime, interval: 1s}

groups:
  - prefix: Device.BulkData.Profile.1
    parameters:
      - {path: Enable, type: xsd:boolean, value: "true", writable: true}
      - {path: Protocol, value: "HTTP", writable: true}
      - {path: EncodingType, value: "JSON", writable: true}
      - {path: ReportingInterval, type: xsd:unsignedInt, value: "60", writable: true}
      - {path: HTTP.URL, value: "`+srv.URL+`", writable: true}
  - prefix: Device.BulkData.Profile.1.Parameter.1
    parameters:
      - {path: Reference, value: "Device.DeviceInfo.UpTime", writable: true}
`), 0o600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() {
		done <- run(ctx, []string{"--standalone", "--history=10m", "--profile=" + profile, "--log-level=error"}, os.Stdout, os.Stderr)
	}()
	select {
	case n := <-got:
		if n != 11 {
			t.Errorf("history was %d reports, want 11 for ten minutes at one a minute", n)
		}
	case err := <-done:
		t.Fatalf("cpe-sim stopped: %v", err)
	case <-time.After(20 * time.Second):
		t.Fatal("no Bulk Data reached the collector")
	}
	cancel()
	<-done
}

func TestStandaloneTakesNoACS(t *testing.T) {
	err := run(context.Background(), []string{"--standalone", "--acs-url=http://example.invalid/", "--profile=x"}, os.Stdout, os.Stderr)
	if err == nil || !strings.Contains(err.Error(), "--standalone") {
		t.Fatalf("got %v", err)
	}
}
