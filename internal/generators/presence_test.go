package generators

import (
	"math/rand" //nolint:gosec
	"testing"
	"time"

	"github.com/ispx-limited/cpe-labs/internal/paramtree"
)

func boolTree(t *testing.T, paths ...string) *paramtree.Tree {
	t.Helper()
	tree := paramtree.New()
	for _, p := range paths {
		if err := tree.Mount(p, paramtree.NewLeaf(paramtree.Value{Type: paramtree.TypeBoolean, Raw: "true", Writable: true})); err != nil {
			t.Fatal(err)
		}
	}
	return tree
}

// A commuter's phone is away on a weekday afternoon and home in the
// evening; a device not in this home is never there; grouped rows decide
// together.
func TestPresenceFollowsTheDay(t *testing.T) {
	at := time.Date(2026, 12, 22, 13, 0, 0, 0, time.Local) // a Tuesday
	tick := func(cfg PresenceConfig, tree *paramtree.Tree, seed int64) string {
		t.Helper()
		g, err := NewPresence(cfg)
		if err != nil {
			t.Fatal(err)
		}
		v, err := g.Tick(tree, rand.New(rand.NewSource(seed)))
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	tree := boolTree(t, "Device.A", "Device.B", "Device.C")
	if v := tick(PresenceConfig{Path: "Device.A", Pattern: "commute", Share: 1, Now: func() time.Time { return at }}, tree, 1); v != "false" {
		t.Errorf("commuter at 13:00 on a weekday: %s", v)
	}
	evening := at.Add(8 * time.Hour)
	if v := tick(PresenceConfig{Path: "Device.A", Pattern: "commute", Share: 1, Now: func() time.Time { return evening }}, tree, 1); v != "true" {
		t.Errorf("commuter at 21:00: %s", v)
	}
	if v := tick(PresenceConfig{Path: "Device.A", Share: 0, Now: func() time.Time { return at }}, tree, 1); v != "false" {
		t.Errorf("a device not in the home: %s", v)
	}
	for seed := int64(0); seed < 20; seed++ {
		tr := boolTree(t, "Device.A", "Device.B")
		a := tick(PresenceConfig{Path: "Device.A", Share: 0.5, Group: "ext"}, tr, seed)
		b := tick(PresenceConfig{Path: "Device.B", Share: 0.5, Group: "ext"}, tr, seed+100)
		if a != b {
			t.Fatalf("seed %d: grouped rows decided apart: %s %s", seed, a, b)
		}
	}
}
