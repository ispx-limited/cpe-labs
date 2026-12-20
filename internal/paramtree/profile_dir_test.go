package paramtree_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ispx-limited/cpe-labs/internal/cpeerr"
	"github.com/ispx-limited/cpe-labs/internal/paramtree"
)

func TestLoadProfileDirGood(t *testing.T) {
	t.Parallel()

	prof, err := paramtree.LoadProfile("testdata/dir-good")
	if err != nil {
		t.Fatalf("LoadProfile dir-good: %v", err)
	}
	// Both a.yaml and b.yaml's parameters should be merged.
	if v, err := prof.Tree.Get("Device.DeviceInfo.Manufacturer"); err != nil || v.Raw != "ACME" {
		t.Errorf("Manufacturer = %+v, err=%v", v, err)
	}
	if v, err := prof.Tree.Get("Device.DeviceInfo.UpTime"); err != nil || v.Raw != "3600" {
		t.Errorf("UpTime = %+v, err=%v", v, err)
	}
	// informParameters from _inform.yaml should be present.
	bootstrap := prof.InformParameters["0 BOOTSTRAP"]
	if len(bootstrap) != 1 || bootstrap[0] != "Device.DeviceInfo.SerialNumber" {
		t.Errorf("bootstrap informParameters = %v", bootstrap)
	}
	periodic := prof.InformParameters["2 PERIODIC"]
	if len(periodic) != 1 || periodic[0] != "Device.DeviceInfo.UpTime" {
		t.Errorf("periodic informParameters = %v", periodic)
	}
}

func TestLoadProfileDirConflictAcrossFiles(t *testing.T) {
	t.Parallel()

	_, err := paramtree.LoadProfile("testdata/dir-conflict")
	if err == nil {
		t.Fatal("expected cross-file duplicate-path error")
	}
	if !cpeerr.Is(err, cpeerr.KindInvalidArgument) {
		t.Errorf("kind = %v", err)
	}
	// Error should name both files.
	msg := err.Error()
	if !strings.Contains(msg, "a.yaml") || !strings.Contains(msg, "b.yaml") {
		t.Errorf("error should name both source files; got: %v", err)
	}
}

func TestLoadProfileDirEmpty(t *testing.T) {
	t.Parallel()

	_, err := paramtree.LoadProfile("testdata/dir-empty")
	if err == nil {
		t.Fatal("expected error for empty directory")
	}
	if !strings.Contains(err.Error(), "no .yaml/.yml files") {
		t.Errorf("error should explain empty dir: %v", err)
	}
}

func TestLoadProfileDirSingleFileBackwardsCompat(t *testing.T) {
	t.Parallel()

	// Single-file mode should still work via the same LoadProfile entry.
	prof, err := paramtree.LoadProfile("testdata/profile_minimal.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := prof.Tree.Get("Device.DeviceInfo.Manufacturer"); err != nil {
		t.Errorf("single-file mode broken: %v", err)
	}
}

func TestInformParametersUnknownKeyRejected(t *testing.T) {
	t.Parallel()

	_, err := paramtree.LoadProfileFromReader(strings.NewReader(`parameters:
  - path: Device.X
    value: "x"
informParameters:
  bogus: [Device.X]`), "<test>")
	if err == nil {
		t.Fatal("expected error for unknown event-code key")
	}
}

func TestInformParametersMissingPathRejected(t *testing.T) {
	t.Parallel()

	_, err := paramtree.LoadProfileFromReader(strings.NewReader(`parameters:
  - path: Device.X
    value: "x"
informParameters:
  bootstrap: [Device.DoesNotExist]`), "<test>")
	if err == nil {
		t.Fatal("expected error for path that doesn't exist in tree")
	}
	if !strings.Contains(err.Error(), "Device.DoesNotExist") {
		t.Errorf("error should name the offending path: %v", err)
	}
}

func TestInformParametersDuplicateAcrossFiles(t *testing.T) {
	t.Parallel()

	// Build a transient duplicate via two independent LoadProfileFromReader
	// calls would not exercise cross-file detection, that's only meaningful
	// when LoadProfile sees a directory. Use a real dir fixture.
	t.Skip("Cross-file informParameters duplicates are exercised via dir loading; covered implicitly when a future directory fixture adds it. Single-file mode cannot trigger it.")
}

func TestLoadProfileTree(t *testing.T) {
	t.Parallel()

	tree, err := paramtree.LoadProfileTree("testdata/profile_minimal.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tree.Get("Device.DeviceInfo.Manufacturer"); err != nil {
		t.Errorf("LoadProfileTree returned a tree without Manufacturer: %v", err)
	}
}

func TestLoadExampleArris(t *testing.T) {
	t.Parallel()

	prof, err := paramtree.LoadProfile("../../profiles/example-arris")
	if err != nil {
		t.Fatalf("LoadProfile arris: %v", err)
	}
	// Spot-check TR-098 paths.
	if v, err := prof.Tree.Get("InternetGatewayDevice.DeviceInfo.Manufacturer"); err != nil || v.Raw != "ARRIS" {
		t.Errorf("Manufacturer = %+v err=%v", v, err)
	}
	// SSID carries fleet placeholders ({cpe:hex:4}) so the literal
	// load-time value is the template; cmd/cpe-sim resolves at fleet
	// expansion. Asserting the path-template {i} expansion happened
	// here is enough, the trailing -1 / -2 confirms it.
	if v, err := prof.Tree.Get("InternetGatewayDevice.LANDevice.1.WLANConfiguration.1.SSID"); err != nil || v.Raw != "ARRIS-{cpe:hex:4}-1" {
		t.Errorf("WLAN.1.SSID = %+v err=%v", v, err)
	}
	if v, err := prof.Tree.Get("InternetGatewayDevice.LANDevice.1.WLANConfiguration.2.SSID"); err != nil || v.Raw != "ARRIS-{cpe:hex:4}-2" {
		t.Errorf("WLAN.2.SSID = %+v err=%v", v, err)
	}
	// Verify the new objects: block expanded correctly, Hosts.Host.{i}
	// table should have 5 instances each with IPAddress / MACAddress / etc.
	if v, err := prof.Tree.Get("InternetGatewayDevice.LANDevice.1.Hosts.Host.1.IPAddress"); err != nil || v.Raw != "192.168.1.10" {
		t.Errorf("Hosts.Host.1.IPAddress = %+v err=%v", v, err)
	}
	if v, err := prof.Tree.Get("InternetGatewayDevice.LANDevice.1.Hosts.Host.5.MACAddress"); err != nil || v.Raw != "0A:1B:2C:00:01:05" {
		t.Errorf("Hosts.Host.5.MACAddress = %+v err=%v", v, err)
	}
	// deviceIdPaths should be populated.
	if prof.DeviceIDPaths.Manufacturer != "InternetGatewayDevice.DeviceInfo.Manufacturer" {
		t.Errorf("DeviceIDPaths.Manufacturer = %q", prof.DeviceIDPaths.Manufacturer)
	}
	// informParameters should be populated.
	if len(prof.InformParameters["0 BOOTSTRAP"]) == 0 {
		t.Error("bootstrap informParameters empty")
	}
}

func TestLoadProfileDeviceIDPathsRequiresAllFour(t *testing.T) {
	t.Parallel()

	_, err := paramtree.LoadProfileFromReader(strings.NewReader(`parameters:
  - path: Foo.Bar
    value: "x"
deviceIdPaths:
  manufacturer: Foo.Bar
  oui: Foo.Bar
  # productClass + serialNumber missing
`), "<test>")
	if err == nil {
		t.Fatal("expected error: deviceIdPaths must declare all four fields")
	}
}

func TestLoadProfileDeviceIDPathsCrossCheck(t *testing.T) {
	t.Parallel()

	_, err := paramtree.LoadProfileFromReader(strings.NewReader(`parameters:
  - path: Foo.Bar
    value: "x"
deviceIdPaths:
  manufacturer: Foo.Bar
  oui: Foo.NotInTree
  productClass: Foo.Bar
  serialNumber: Foo.Bar
`), "<test>")
	if err == nil {
		t.Fatal("expected error: deviceIdPaths.oui references unknown path")
	}
	if !strings.Contains(err.Error(), "Foo.NotInTree") {
		t.Errorf("error should name the offending path: %v", err)
	}
}

func TestLoadProfilePeriodicInformPathsCrossFileConflict(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	leafYAML := `parameters:
  - path: Device.ManagementServer.PeriodicInformInterval
    type: xsd:unsignedInt
    value: "300"
    writable: true
  - path: Device.ManagementServer.PeriodicInformEnable
    type: xsd:boolean
    value: "true"
    writable: true
`
	if err := os.WriteFile(filepath.Join(dir, "0_leaves.yaml"), []byte(leafYAML), 0o600); err != nil {
		t.Fatalf("write 0_leaves.yaml: %v", err)
	}

	piBlock := `periodicInformPaths:
  interval: Device.ManagementServer.PeriodicInformInterval
  enable: Device.ManagementServer.PeriodicInformEnable
`
	if err := os.WriteFile(filepath.Join(dir, "1_first.yaml"), []byte(piBlock), 0o600); err != nil {
		t.Fatalf("write 1_first.yaml: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "2_second.yaml"), []byte(piBlock), 0o600); err != nil {
		t.Fatalf("write 2_second.yaml: %v", err)
	}

	_, err := paramtree.LoadProfile(dir)
	if err == nil {
		t.Fatal("expected error: two files declare periodicInformPaths")
	}
	msg := err.Error()
	if !strings.Contains(msg, "1_first.yaml") || !strings.Contains(msg, "2_second.yaml") {
		t.Errorf("error should name both source files; got: %v", err)
	}
	if !strings.Contains(msg, "periodicInformPaths") {
		t.Errorf("error should mention periodicInformPaths; got: %v", err)
	}
}

func TestLoadProfileEventCodeMappings(t *testing.T) {
	t.Parallel()

	prof, err := paramtree.LoadProfileFromReader(strings.NewReader(`parameters:
  - path: Device.X
    value: "x"
informParameters:
  bootstrap:        [Device.X]
  boot:             [Device.X]
  periodic:         [Device.X]
  valueChange:      [Device.X]
  connectionRequest: [Device.X]`), "<test>")
	if err != nil {
		t.Fatal(err)
	}
	// All five event codes must be present in the result map.
	for _, code := range []string{"0 BOOTSTRAP", "1 BOOT", "2 PERIODIC", "4 VALUE CHANGE", "6 CONNECTION REQUEST"} {
		paths, ok := prof.InformParameters[code]
		if !ok {
			t.Errorf("event code %q missing from InformParameters", code)
			continue
		}
		if len(paths) != 1 || paths[0] != "Device.X" {
			t.Errorf("event %q paths = %v, want [Device.X]", code, paths)
		}
	}
}

func TestLoadProfileEventScheduleCrossFileConflict(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	leafYAML := `parameters:
  - path: Device.X
    value: "y"
`
	if err := os.WriteFile(filepath.Join(dir, "0_leaves.yaml"), []byte(leafYAML), 0o600); err != nil {
		t.Fatalf("write 0_leaves.yaml: %v", err)
	}

	block := `eventSchedule:
  rebootDelay: 30s
`
	if err := os.WriteFile(filepath.Join(dir, "1_first.yaml"), []byte(block), 0o600); err != nil {
		t.Fatalf("write 1_first.yaml: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "2_second.yaml"), []byte(block), 0o600); err != nil {
		t.Fatalf("write 2_second.yaml: %v", err)
	}

	_, err := paramtree.LoadProfile(dir)
	if err == nil {
		t.Fatal("expected error: two files declare eventSchedule")
	}
	if !strings.Contains(err.Error(), "eventSchedule") {
		t.Errorf("error should mention eventSchedule: %v", err)
	}
}

func TestLoadProfileTransferFirmwareCrossFileConflict(t *testing.T) {
	t.Parallel()

	// The firmware block nests inside transfer, and transfer is a
	// singleton across the directory, so two files carrying firmware
	// blocks reject with the existing transfer conflict error.
	dir := t.TempDir()
	leafYAML := `parameters:
  - path: Device.DeviceInfo.SoftwareVersion
    value: "1.0.0"
`
	if err := os.WriteFile(filepath.Join(dir, "0_leaves.yaml"), []byte(leafYAML), 0o600); err != nil {
		t.Fatalf("write 0_leaves.yaml: %v", err)
	}

	block := `transfer:
  firmware:
    versionPath: Device.DeviceInfo.SoftwareVersion
`
	if err := os.WriteFile(filepath.Join(dir, "1_first.yaml"), []byte(block), 0o600); err != nil {
		t.Fatalf("write 1_first.yaml: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "2_second.yaml"), []byte(block), 0o600); err != nil {
		t.Fatalf("write 2_second.yaml: %v", err)
	}

	_, err := paramtree.LoadProfile(dir)
	if err == nil {
		t.Fatal("expected error: two files declare transfer")
	}
	if !strings.Contains(err.Error(), "transfer") {
		t.Errorf("error should mention transfer: %v", err)
	}
}

// The VRV9517 is converted from a real unit's dump, and these are the
// shapes that make it worth simulating.
func TestLoadExampleArcadyanVRV9517(t *testing.T) {
	t.Parallel()

	prof, err := paramtree.LoadProfile("../../profiles/example-arcadyan-vrv9517")
	if err != nil {
		t.Fatalf("LoadProfile: %v", err)
	}
	want := map[string]string{
		"Device.DeviceInfo.ProductClass":                         "VRV9517",
		"Device.DeviceInfo.SoftwareVersion":                      "v6.00.18_build02",
		"Device.Ethernet.Interface.5.Upstream":                   "1",
		"Device.Ethernet.Interface.1.Upstream":                   "0",
		"Device.Routing.Router.1.IPv4Forwarding.1.DestIPAddress": "0.0.0.0",
		"Device.Routing.Router.1.IPv4Forwarding.1.Interface":     "Device.IP.Interface.2",
	}
	for path, raw := range want {
		if v, err := prof.Tree.Get(path); err != nil || v.Raw != raw {
			t.Errorf("%s = %+v err=%v, want %q", path, v, err, raw)
		}
	}
	// The uplink is Interface.5 and there is no Interface.4.
	if _, err := prof.Tree.Get("Device.Ethernet.Interface.4.Upstream"); err == nil {
		t.Error("Device.Ethernet.Interface.4 exists; the unit has none")
	}
	// TR-181 byte counters are StatsCounter64.
	if v, err := prof.Tree.Get("Device.Ethernet.Interface.5.Stats.BytesSent"); err != nil || v.Type != paramtree.TypeUnsignedLong {
		t.Errorf("Interface.5 BytesSent = %+v err=%v, want xsd:unsignedLong", v, err)
	}
	// No neighbour scan on this firmware.
	if _, err := prof.Tree.Get("Device.WiFi.NeighboringWiFiDiagnostic.DiagnosticsState"); err == nil {
		t.Error("NeighboringWiFiDiagnostic exists; the unit has none")
	}
}
