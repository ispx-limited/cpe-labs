package main

import (
	"fmt"
	"math/rand" //nolint:gosec // naming, not security
	"strings"
)

// Host names as home devices give themselves: Samsung's "Name-s-Model",
// Apple's bare "iPhone" or "Names-iPad", Windows' DESKTOP-XXXXXXX, and the
// vendor prefix and hex of smart-home kit. The first names are invented.
var (
	hostFirstNames = []string{"Olivia", "Amelia", "Isla", "Ava", "Lily", "Grace", "Mia", "Ella", "Sophie", "Ruby",
		"Evie", "Chloe", "Noah", "Oliver", "George", "Leo", "Harry", "Jack", "Charlie", "Alfie", "Theo", "Arthur",
		"Daniel", "Ryan", "Sam", "Priya", "Aisha", "Tom", "Ben", "Zara", "Hannah", "Josh", "Megan", "Rhys"}
	hostSamsung = []string{"S23", "S23-Ultra", "S24", "S24-Ultra", "S22", "A54", "A35", "A15", "A25", "Z-Flip5", "Z-Fold5", "S21-FE"}
)

// hostName is a host name for a device of kind: android, iphone, tablet,
// watch, laptop, tv, stick, console, speaker, smarthome, doorbell, camera,
// printer or extender. Anything after a dot in kind only tells rows apart.
func hostName(kind string, rng *rand.Rand) (string, error) {
	kind, _, _ = strings.Cut(kind, ".")
	// Streams for specs that differ in one character start out alike, so
	// rows of one device would pick alike; mixing the seed apart fixes it.
	z := uint64(rng.Int63()) + 0x9e3779b97f4a7c15
	z = (z ^ (z >> 30)) * 0xbf58476d1ce4e5b9
	z = (z ^ (z >> 27)) * 0x94d049bb133111eb
	rng = rand.New(rand.NewSource(int64(z ^ (z >> 31)))) //nolint:gosec // naming, not security
	pick := func(s ...string) string { return s[rng.Intn(len(s))] }
	hex := func(n int) string {
		b := make([]byte, n)
		for i := range b {
			b[i] = "0123456789abcdef"[rng.Intn(16)]
		}
		return string(b)
	}
	alnum := func(n int) string {
		b := make([]byte, n)
		for i := range b {
			b[i] = "ABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789"[rng.Intn(36)]
		}
		return string(b)
	}
	who := pick(hostFirstNames...)
	r := rng.Float64()
	switch kind {
	case "android":
		switch {
		case r < 0.5:
			return who + "-s-" + pick(hostSamsung...), nil
		case r < 0.65:
			return "Galaxy-" + pick(hostSamsung...), nil
		case r < 0.85:
			return pick("POCO-C40", "REDMI-12C", "Pixel-8", "Pixel-7a", "Samsung"), nil
		}
		return "android-" + hex(16), nil
	case "iphone":
		if r < 0.6 {
			return "iPhone", nil
		}
		return who + "s-iPhone", nil
	case "tablet":
		return pick("iPad", who+"s-iPad", "Galaxy-Tab-A9", who+"-s-Tab-S9"), nil
	case "watch":
		return pick("Watch", "Watch", "Galaxy-Watch6"), nil
	case "laptop":
		return pick("DESKTOP-"+alnum(7), "LAPTOP-"+alnum(8), who+"s-Air", "MacBookAir"), nil
	case "tv":
		return pick("LGwebOSTV", "TOSHIBA-TV", fmt.Sprintf("%dHisenseRokuTV", 40+rng.Intn(36)), "Android TV", "RokuExpress4K"), nil
	case "stick":
		return pick("firestick-"+hex(12), "amazon-"+hex(12), "Chromecast"), nil
	case "console":
		return pick("XBOX", "XBOXONE", "XBOXONEX", fmt.Sprintf("PS5-%d", 100+rng.Intn(900))), nil
	case "speaker":
		return pick("Google-Nest-Mini", "amazon-"+hex(12), "Sonos-One", "Echo-Dot-"+hex(4)), nil
	case "smarthome":
		return pick("myHivehub", "tado", "wiz_"+hex(6), "ESP_"+strings.ToUpper(hex(6)), "Philips-hue"), nil
	case "doorbell":
		return pick("Ring-"+hex(6), "RingDoorbell-"+hex(2)), nil
	case "camera":
		return pick("RingFloodlightCam-"+hex(2), "Ring-"+hex(6)), nil
	case "printer":
		return pick("EPSON"+strings.ToUpper(hex(6)), "HP"+strings.ToUpper(hex(6)), "BRW"+strings.ToUpper(hex(12))), nil
	case "extender":
		return "x5042-" + hex(4), nil
	}
	return "", fmt.Errorf("hostname %q: not a kind of device", kind)
}
