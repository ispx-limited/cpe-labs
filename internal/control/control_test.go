package control_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"github.com/ispx-limited/cpe-labs/internal/control"
	"github.com/ispx-limited/cpe-labs/internal/cwmp/cr"
	"github.com/ispx-limited/cpe-labs/internal/paramtree"
)

const (
	ssidPath   = "Device.WiFi.SSID.1.SSID"
	serialPath = "Device.DeviceInfo.SerialNumber"
	uptimePath = "Device.DeviceInfo.UpTime"
)

type fixture struct {
	srv       *httptest.Server
	tree      *paramtree.Tree
	reach     []cr.Reachability
	informs   int
	informErr error
	accepted  uint64
	answered  uint64
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	tree := paramtree.New()
	for path, v := range map[string]paramtree.Value{
		ssidPath:   {Type: paramtree.TypeString, Raw: "home", Writable: true},
		serialPath: {Type: paramtree.TypeString, Raw: "SN1"},
		uptimePath: {Type: paramtree.TypeUnsignedInt, Raw: "10"},
	} {
		if err := tree.Mount(path, paramtree.NewLeaf(v)); err != nil {
			t.Fatalf("mount %s: %v", path, err)
		}
	}
	f := &fixture{tree: tree}
	s := control.New()
	s.Register(&control.CPE{
		ID: "cpe-0", Serial: "SN1", Tree: tree,
		SetReachability:    func(r cr.Reachability) error { f.reach = append(f.reach, r); return nil },
		Inform:             func(context.Context) error { f.informs++; return f.informErr },
		ConnectionRequests: func() (uint64, uint64) { return f.accepted, f.answered },
	})
	s.Register(&control.CPE{ID: "usp-only", Serial: "SN2", Tree: paramtree.New()})
	f.srv = httptest.NewServer(s.Handler())
	t.Cleanup(f.srv.Close)
	return f
}

func (f *fixture) do(t *testing.T, method, path string, body any) (int, map[string]any) {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		if err := json.NewEncoder(&buf).Encode(body); err != nil {
			t.Fatal(err)
		}
	}
	req, err := http.NewRequest(method, f.srv.URL+path, &buf)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	out := map[string]any{}
	_ = json.NewDecoder(resp.Body).Decode(&out)
	return resp.StatusCode, out
}

func TestListNamesEachCPEOnce(t *testing.T) {
	f := newFixture(t)
	status, out := f.do(t, http.MethodGet, "/cpes", nil)
	if status != http.StatusOK {
		t.Fatalf("status = %d", status)
	}
	cpes, _ := out["cpes"].([]any)
	if len(cpes) != 2 {
		t.Fatalf("cpes = %v, want two", out["cpes"])
	}
}

// A device is addressed by its id or by its serial number, since the
// serial is what an ACS knows it by.
func TestParametersAreReadByIDAndBySerial(t *testing.T) {
	f := newFixture(t)
	for _, who := range []string{"cpe-0", "SN1"} {
		status, out := f.do(t, http.MethodGet, "/cpes/"+who+"/parameters?path="+url.QueryEscape(ssidPath), nil)
		if status != http.StatusOK {
			t.Fatalf("%s: status = %d (%v)", who, status, out)
		}
		params, _ := out["parameters"].(map[string]any)
		if params[ssidPath] != "home" {
			t.Fatalf("%s: SSID = %v, want home", who, params[ssidPath])
		}
	}
}

func TestAPathEndingInADotReadsTheSubtree(t *testing.T) {
	f := newFixture(t)
	status, out := f.do(t, http.MethodGet, "/cpes/cpe-0/parameters?path=Device.DeviceInfo.", nil)
	if status != http.StatusOK {
		t.Fatalf("status = %d (%v)", status, out)
	}
	params, _ := out["parameters"].(map[string]any)
	if len(params) != 2 || params[serialPath] != "SN1" || params[uptimePath] != "10" {
		t.Fatalf("parameters = %v, want the two DeviceInfo leaves", params)
	}
}

// The change is the device's own, so it lands on a leaf the ACS may not
// write as readily as on one it may.
func TestALocalChangeLandsInTheTree(t *testing.T) {
	f := newFixture(t)
	status, out := f.do(t, http.MethodPatch, "/cpes/cpe-0/parameters",
		map[string]any{"parameters": map[string]string{ssidPath: "changed-in-gui", serialPath: "SN1-B"}})
	if status != http.StatusNoContent {
		t.Fatalf("status = %d (%v)", status, out)
	}
	for path, want := range map[string]string{ssidPath: "changed-in-gui", serialPath: "SN1-B"} {
		v, err := f.tree.Get(path)
		if err != nil || v.Raw != want {
			t.Fatalf("%s = %q (%v), want %q", path, v.Raw, err, want)
		}
	}
}

// One bad value leaves every value as it was: a half-applied change is
// a device state no test asked for.
func TestABadValueWritesNothing(t *testing.T) {
	f := newFixture(t)
	status, _ := f.do(t, http.MethodPatch, "/cpes/cpe-0/parameters",
		map[string]any{"parameters": map[string]string{ssidPath: "other", uptimePath: "not-a-number"}})
	if status != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", status)
	}
	if v, _ := f.tree.Get(ssidPath); v.Raw != "home" {
		t.Fatalf("SSID = %q, want it untouched", v.Raw)
	}
}

func TestUnknownCPEAndPathAreNotFound(t *testing.T) {
	f := newFixture(t)
	if status, _ := f.do(t, http.MethodGet, "/cpes/nobody/parameters?path="+ssidPath, nil); status != http.StatusNotFound {
		t.Fatalf("unknown CPE: status = %d, want 404", status)
	}
	if status, _ := f.do(t, http.MethodGet, "/cpes/cpe-0/parameters?path=Device.Nope", nil); status != http.StatusNotFound {
		t.Fatalf("unknown path: status = %d, want 404", status)
	}
}

func TestConnectionRequestModesReachTheListener(t *testing.T) {
	f := newFixture(t)
	for _, mode := range []string{"silent", "refuse", "answer"} {
		if status, out := f.do(t, http.MethodPut, "/cpes/cpe-0/connection-request", map[string]string{"mode": mode}); status != http.StatusNoContent {
			t.Fatalf("%s: status = %d (%v)", mode, status, out)
		}
	}
	want := []cr.Reachability{cr.Silent, cr.Refuse, cr.Answer}
	if len(f.reach) != len(want) {
		t.Fatalf("modes = %v, want %v", f.reach, want)
	}
	for i := range want {
		if f.reach[i] != want[i] {
			t.Fatalf("modes = %v, want %v", f.reach, want)
		}
	}
	if status, _ := f.do(t, http.MethodPut, "/cpes/cpe-0/connection-request", map[string]string{"mode": "sideways"}); status != http.StatusBadRequest {
		t.Fatalf("unknown mode: status = %d, want 400", status)
	}
}

func TestInformRunsASessionAndReportsItsFailure(t *testing.T) {
	f := newFixture(t)
	if status, _ := f.do(t, http.MethodPost, "/cpes/cpe-0/inform", nil); status != http.StatusNoContent || f.informs != 1 {
		t.Fatalf("status = %d, informs = %d", status, f.informs)
	}
	f.informErr = errors.New("acs unreachable")
	if status, _ := f.do(t, http.MethodPost, "/cpes/cpe-0/inform", nil); status != http.StatusBadGateway {
		t.Fatalf("failed session: status = %d, want 502", status)
	}
}

// A device with no listener or no CWMP session says so, rather than
// accepting a change that does nothing.
func TestADeviceWithoutTheFeatureSaysSo(t *testing.T) {
	f := newFixture(t)
	if status, _ := f.do(t, http.MethodPut, "/cpes/usp-only/connection-request", map[string]string{"mode": "silent"}); status != http.StatusConflict {
		t.Fatalf("connection-request: status = %d, want 409", status)
	}
	if status, _ := f.do(t, http.MethodPost, "/cpes/usp-only/inform", nil); status != http.StatusConflict {
		t.Fatalf("inform: status = %d, want 409", status)
	}
}

// A test that wakes a device needs to know when the session the wake
// started has ended, which the ACS is never told. The device says how
// many connection requests it accepted and how many a finished session
// has answered.
func TestACPEReportsItsConnectionRequests(t *testing.T) {
	f := newFixture(t)
	f.accepted, f.answered = 3, 2
	status, out := f.do(t, http.MethodGet, "/cpes/SN1", nil)
	if status != http.StatusOK {
		t.Fatalf("status = %d (%v)", status, out)
	}
	crs, _ := out["connection_requests"].(map[string]any)
	if crs["accepted"] != float64(3) || crs["answered"] != float64(2) {
		t.Fatalf("connection_requests = %v, want accepted 3 and answered 2", out["connection_requests"])
	}

	status, out = f.do(t, http.MethodGet, "/cpes/usp-only", nil)
	if status != http.StatusOK {
		t.Fatalf("status = %d", status)
	}
	if _, has := out["connection_requests"]; has {
		t.Fatal("a device that does not speak CWMP reported connection requests")
	}
}
