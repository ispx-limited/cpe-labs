package generators

import (
	"math/rand"
	"strconv"
	"testing"
	"time"

	"github.com/ispx-limited/cpe-labs/internal/paramtree"
)

func newIntTree(t *testing.T, path string, initial int64) *paramtree.Tree {
	t.Helper()
	tree := paramtree.New()
	if err := tree.Mount(path, paramtree.NewLeaf(paramtree.Value{
		Type:     paramtree.TypeInt,
		Raw:      strconv.FormatInt(initial, 10),
		Writable: true,
	})); err != nil {
		t.Fatalf("mount: %v", err)
	}
	return tree
}

func TestDriftStaysInBand(t *testing.T) {
	t.Parallel()

	tree := newIntTree(t, "Device.WiFi.Radio.1.Stats.Noise", -90)
	g, err := NewDrift(DriftConfig{Path: "Device.WiFi.Radio.1.Stats.Noise", Min: -110, Max: -70, StepMax: 3})
	if err != nil {
		t.Fatal(err)
	}
	rng := rand.New(rand.NewSource(42))
	for i := 0; i < 1000; i++ {
		raw, err := g.Tick(tree, rng)
		if err != nil {
			t.Fatalf("tick %d: %v", i, err)
		}
		v, _ := strconv.ParseInt(raw, 10, 64)
		if v < -110 || v > -70 {
			t.Fatalf("tick %d: %d outside [-110, -70]", i, v)
		}
	}
}

func TestDriftClampsAfterSPVOutOfBand(t *testing.T) {
	t.Parallel()

	// Tree starts at 9999, way above Max=100. First Tick should clamp.
	tree := newIntTree(t, "Device.X", 9999)
	g, err := NewDrift(DriftConfig{Path: "Device.X", Min: 0, Max: 100, StepMax: 5})
	if err != nil {
		t.Fatal(err)
	}
	rng := rand.New(rand.NewSource(1))
	raw, err := g.Tick(tree, rng)
	if err != nil {
		t.Fatal(err)
	}
	v, _ := strconv.ParseInt(raw, 10, 64)
	if v < 95 || v > 100 {
		t.Errorf("clamp+drift = %d, want in [95, 100] (clamped Max=100 ± StepMax=5)", v)
	}
}

func TestDriftValidation(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		cfg  DriftConfig
	}{
		{"empty path", DriftConfig{Min: 0, Max: 10, StepMax: 1}},
		{"min equal max", DriftConfig{Path: "X", Min: 5, Max: 5, StepMax: 1}},
		{"min greater than max", DriftConfig{Path: "X", Min: 10, Max: 5, StepMax: 1}},
		{"stepMax zero", DriftConfig{Path: "X", Min: 0, Max: 10, StepMax: 0}},
		{"stepMax negative", DriftConfig{Path: "X", Min: 0, Max: 10, StepMax: -1}},
	}
	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			if _, err := NewDrift(tc.cfg); err == nil {
				t.Errorf("expected error for %s", tc.name)
			}
		})
	}
}

// A pulled drift settles about its centre rather than reaching a bound,
// and Daily moves that centre up into the evening.
func TestDriftIsPulledToItsCentreAndFollowsTheDay(t *testing.T) {
	for _, tc := range []struct {
		hour int
		low  int64
		high int64
	}{{14, -64, -56}, {20, -44, -36}} {
		at := time.Date(2026, 1, 1, tc.hour, 0, 0, 0, time.Local)
		g, err := NewDrift(DriftConfig{Path: "Device.X.Gauge", Min: -80, Max: -20, StepMax: 1, Center: -60, Pull: 0.3, Daily: 0.66,
			Now: func() time.Time { return at }})
		if err != nil {
			t.Fatal(err)
		}
		tree := newIntTree(t, "Device.X.Gauge", -80)
		rng := rand.New(rand.NewSource(1)) //nolint:gosec
		var v string
		for range 200 {
			if v, err = g.Tick(tree, rng); err != nil {
				t.Fatal(err)
			}
		}
		n, _ := strconv.ParseInt(v, 10, 64)
		if n < tc.low || n > tc.high {
			t.Errorf("at %02d:00 it settled at %d, want %d to %d", tc.hour, n, tc.low, tc.high)
		}
	}
}
