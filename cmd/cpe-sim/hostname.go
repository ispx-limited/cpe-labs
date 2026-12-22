package main

import (
	"fmt"
	"math/rand" //nolint:gosec // naming, not security
	"strings"

	"github.com/ispx-limited/cpe-labs/internal/paramtree"
)

// hostName is a host name for a device of kind, drawn from the profile's
// hostNames block. Anything after a dot in kind only tells rows apart.
func hostName(names *paramtree.HostNames, kind string, rng *rand.Rand) (string, error) {
	if names == nil {
		return "", fmt.Errorf("hostname %q: the profile declares no hostNames", kind)
	}
	kind, _, _ = strings.Cut(kind, ".")
	// Streams for specs that differ in one character start out alike, so
	// rows of one device would pick alike; mixing the seed apart fixes it.
	z := uint64(rng.Int63()) + 0x9e3779b97f4a7c15
	z = (z ^ (z >> 30)) * 0xbf58476d1ce4e5b9
	z = (z ^ (z >> 27)) * 0x94d049bb133111eb
	return names.Name(kind, rand.New(rand.NewSource(int64(z^(z>>31))))) //nolint:gosec // naming, not security
}
