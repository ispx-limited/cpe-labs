package main

import (
	"math/rand" //nolint:gosec
	"regexp"
	"testing"

	"github.com/ispx-limited/cpe-labs/internal/paramtree"
)

// The example profile's kinds name themselves the way that kind of device
// does, and the same stream gives the same name.
func TestExampleHostNamesLookLikeTheirKind(t *testing.T) {
	prof, err := paramtree.LoadProfile("../../profiles/example-wifi-analytics")
	if err != nil {
		t.Fatal(err)
	}
	names := prof.Fleet.HostNames
	want := map[string]*regexp.Regexp{
		"iphone":    regexp.MustCompile(`^(iPhone|[A-Z][a-z]+s-iPhone)$`),
		"laptop.2":  regexp.MustCompile(`^(DESKTOP-[A-Z0-9]{7}|LAPTOP-[A-Z0-9]{8}|[A-Z][a-z]+s-Air|MacBookAir)$`),
		"stick":     regexp.MustCompile(`^(firestick-[0-9a-f]{12}|amazon-[0-9a-f]{12}|Chromecast)$`),
		"smarthome": regexp.MustCompile(`^(myHivehub|tado|wiz_[0-9a-f]{6}|ESP_[0-9A-F]{6}|Philips-hue)$`),
		"tv":        regexp.MustCompile(`^(LGwebOSTV|TOSHIBA-TV|Android TV|RokuExpress4K|(4\d|5\d|6\d|7[0-5])HisenseRokuTV)$`),
	}
	for kind, re := range want {
		for seed := int64(0); seed < 50; seed++ {
			a, err := hostName(names, kind, rand.New(rand.NewSource(seed)))
			if err != nil {
				t.Fatal(err)
			}
			b, _ := hostName(names, kind, rand.New(rand.NewSource(seed)))
			if !re.MatchString(a) || a != b {
				t.Fatalf("%s: %q, then %q", kind, a, b)
			}
		}
	}
	if _, err := hostName(names, "toaster", rand.New(rand.NewSource(1))); err == nil {
		t.Error("a kind the profile does not name is accepted")
	}
	if _, err := hostName(nil, "iphone", rand.New(rand.NewSource(1))); err == nil {
		t.Error("a profile with no hostNames names a host")
	}
}
