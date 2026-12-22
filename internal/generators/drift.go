package generators

import (
	"errors"
	"fmt"
	"math"
	"math/rand" //nolint:gosec // behavior randomness, not security
	"strconv"
	"time"

	"github.com/ispx-limited/cpe-labs/internal/paramtree"
)

// DriftConfig configures a drift Generator.
type DriftConfig struct {
	Path    string
	Min     int64
	Max     int64
	StepMax int64
	// Center, Pull and Daily: see paramtree.DriftParams. A zero Center
	// with Pull 0 changes nothing.
	Center int64
	Pull   float64
	Daily  float64
	// Vary moves Center once, by up to Vary either way.
	Vary int64
	// Now is the time source for Daily; nil is time.Now.
	Now func() time.Time
}

// NewDrift validates cfg and returns a drift Generator.
//
// Behavior: each Tick reads the leaf's current Raw, picks a uniform
// delta in [-StepMax, +StepMax] from the per-CPE rng, adds it, and
// clamps the result to [Min, Max]. Models gauges (RSSI, CPU%, temp).
//
// If the leaf is outside [Min, Max] (e.g., set there by SPV), the
// next Tick clamps to the nearest bound and proceeds.
func NewDrift(cfg DriftConfig) (Generator, error) {
	if cfg.Path == "" {
		return nil, errors.New("generators.NewDrift: Path is required")
	}
	if cfg.Min >= cfg.Max {
		return nil, fmt.Errorf("generators.NewDrift: Min (%d) must be < Max (%d)", cfg.Min, cfg.Max)
	}
	if cfg.StepMax <= 0 {
		return nil, fmt.Errorf("generators.NewDrift: StepMax must be > 0, got %d", cfg.StepMax)
	}
	return &driftGen{cfg: cfg}, nil
}

type driftGen struct {
	cfg DriftConfig
	// shifted is whether Vary has moved Center for this CPE yet.
	shifted bool
}

func (g *driftGen) Path() string { return g.cfg.Path }

func (g *driftGen) Tick(tree *paramtree.Tree, rng *rand.Rand) (string, error) {
	cur, err := tree.Get(g.cfg.Path)
	if err != nil {
		return "", err
	}
	state, err := strconv.ParseInt(cur.Raw, 10, 64)
	if err != nil {
		// SPV may have written something unparseable; reset to mid-band.
		state = (g.cfg.Min + g.cfg.Max) / 2
	}
	if state < g.cfg.Min {
		state = g.cfg.Min
	} else if state > g.cfg.Max {
		state = g.cfg.Max
	}

	var delta int64
	if rng != nil {
		// Uniform in [-StepMax, +StepMax].
		span := 2*g.cfg.StepMax + 1
		delta = rng.Int63n(span) - g.cfg.StepMax
	}
	if g.cfg.Vary > 0 && rng != nil && !g.shifted {
		g.cfg.Center = max(g.cfg.Min, min(g.cfg.Max, g.cfg.Center+rng.Int63n(2*g.cfg.Vary+1)-g.cfg.Vary))
		g.shifted = true
	}
	if g.cfg.Pull > 0 {
		target := float64(g.cfg.Center)
		if g.cfg.Daily > 0 {
			target += g.cfg.Daily * float64(g.cfg.Max-g.cfg.Min) / 2 * (2*evening(now(g.cfg.Now)) - 1)
		}
		delta += int64(math.Round(g.cfg.Pull * (target - float64(state))))
	}
	next := state + delta
	if next < g.cfg.Min {
		next = g.cfg.Min
	} else if next > g.cfg.Max {
		next = g.cfg.Max
	}
	raw := strconv.FormatInt(next, 10)
	if err := tree.SetSystem(g.cfg.Path, raw); err != nil {
		return "", err
	}
	return raw, nil
}
