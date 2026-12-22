package main

import (
	"math/rand" //nolint:gosec
	"regexp"
	"testing"
)

// Each kind of device names itself the way that kind does, and the same
// stream gives the same name.
func TestHostNamesLookLikeTheirKind(t *testing.T) {
	want := map[string]*regexp.Regexp{
		"iphone":    regexp.MustCompile(`^(iPhone|[A-Z][a-z]+s-iPhone)$`),
		"laptop.2":  regexp.MustCompile(`^(DESKTOP-[A-Z0-9]{7}|LAPTOP-[A-Z0-9]{8}|[A-Z][a-z]+s-Air|MacBookAir)$`),
		"stick":     regexp.MustCompile(`^(firestick-[0-9a-f]{12}|amazon-[0-9a-f]{12}|Chromecast)$`),
		"smarthome": regexp.MustCompile(`^(myHivehub|tado|wiz_[0-9a-f]{6}|ESP_[0-9A-F]{6}|Philips-hue)$`),
	}
	for kind, re := range want {
		for seed := int64(0); seed < 50; seed++ {
			a, err := hostName(kind, rand.New(rand.NewSource(seed)))
			if err != nil {
				t.Fatal(err)
			}
			b, _ := hostName(kind, rand.New(rand.NewSource(seed)))
			if !re.MatchString(a) || a != b {
				t.Fatalf("%s: %q, then %q", kind, a, b)
			}
		}
	}
	if _, err := hostName("toaster", rand.New(rand.NewSource(1))); err == nil {
		t.Error("an unknown kind is accepted")
	}
}
