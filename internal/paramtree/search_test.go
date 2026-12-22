package paramtree

import (
	"strings"
	"testing"
)

func TestInstancesAndSearchPaths(t *testing.T) {
	tree := New()
	for _, p := range []string{"Device.WiFi.SSID.1.SSID", "Device.WiFi.SSID.2.SSID", "Device.WiFi.SSID.Count"} {
		if err := tree.Mount(p, NewLeaf(Value{Type: TypeString, Raw: "x"})); err != nil {
			t.Fatal(err)
		}
	}
	if got := strings.Join(tree.Instances("Device.WiFi.SSID."), ","); got != "Device.WiFi.SSID.1.,Device.WiFi.SSID.2." {
		t.Errorf("Instances = %s", got)
	}
	if got := tree.Instances("Device.Nope."); len(got) != 0 {
		t.Errorf("Instances of a missing table = %v", got)
	}
	if got := strings.Join(tree.ExpandSearchPath("Device.WiFi.SSID.*.SSID"), ","); got != "Device.WiFi.SSID.1.SSID,Device.WiFi.SSID.2.SSID" {
		t.Errorf("ExpandSearchPath = %s", got)
	}
}
