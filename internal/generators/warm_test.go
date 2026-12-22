package generators

import (
	"math/rand" //nolint:gosec
	"strconv"
	"testing"
	"time"

	"github.com/ispx-limited/cpe-labs/internal/paramtree"
)

// A warm start runs each generator at its own interval through the span,
// on the simulated clock, and calls back at every step.
func TestWarmStartRunsTheSpan(t *testing.T) {
	tree := newCounterTree(t, 0)
	cfg := paramtree.GeneratorConfig{Path: "Device.Stats.BytesSent", Type: "counter", Interval: time.Minute,
		Counter: &paramtree.CounterParams{Min: 0, Max: 1 << 40, Step: 100, Ceiling: 1 << 40}}
	from := time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)
	steps := 0
	if err := WarmStart(tree, []paramtree.GeneratorConfig{cfg}, rand.New(rand.NewSource(1)), from, from.Add(24*time.Hour), 15*time.Second, func(time.Time) { steps++ }); err != nil {
		t.Fatal(err)
	}
	v, _ := tree.Get("Device.Stats.BytesSent")
	n, _ := strconv.Atoi(v.Raw)
	if steps != 24*60*4+1 || n != (24*60+1)*100 {
		t.Errorf("%d steps, counter %d", steps, n)
	}
}
