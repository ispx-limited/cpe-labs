package generators

import (
	"errors"
	"math/rand" //nolint:gosec // behavior randomness, not security
	"sync"
	"time"

	"github.com/ispx-limited/cpe-labs/internal/paramtree"
)

// PresenceConfig configures a presence generator; see paramtree.PresenceParams.
type PresenceConfig struct {
	Path    string
	Pattern string
	Share   float64
	Group   string
	// Now is the time source; nil is time.Now.
	Now func() time.Time
}

// NewPresence returns a generator that writes whether a home's device is
// connected: true while its daily pattern has it home and on, false
// otherwise, and false always in a home it is not in.
func NewPresence(cfg PresenceConfig) (Generator, error) {
	if cfg.Path == "" {
		return nil, errors.New("generators.NewPresence: Path is required")
	}
	return &presenceGen{cfg: cfg}, nil
}

type presenceGen struct {
	cfg     PresenceConfig
	decided bool
	member  bool
	// shift moves this device's day by up to an hour either way, so a
	// home's phones do not all leave on the same minute.
	shift time.Duration
	// days is which days a visitor comes, a bit per weekday.
	days uint8
}

// groups holds the share decisions of grouped rows, per CPE tree.
var (
	groupsMu sync.Mutex
	groups   = map[*paramtree.Tree]map[string]bool{}
)

func (g *presenceGen) Path() string { return g.cfg.Path }

func (g *presenceGen) Tick(tree *paramtree.Tree, rng *rand.Rand) (string, error) {
	if !g.decided {
		g.decided = true
		roll := func() bool { return rng == nil || rng.Float64() < g.cfg.Share }
		if g.cfg.Group == "" {
			g.member = roll()
		} else {
			groupsMu.Lock()
			if groups[tree] == nil {
				groups[tree] = map[string]bool{}
			}
			m, ok := groups[tree][g.cfg.Group]
			if !ok {
				m = roll()
				groups[tree][g.cfg.Group] = m
			}
			groupsMu.Unlock()
			g.member = m
		}
		if rng != nil {
			g.shift = time.Duration((rng.Float64()*2 - 1) * float64(time.Hour))
			g.days = uint8(rng.Intn(128)) | 1<<uint(rng.Intn(7))
		}
	}
	raw := "false"
	if g.member && here(g.cfg.Pattern, now(g.cfg.Now).Add(g.shift), g.days) {
		raw = "true"
	}
	if err := tree.SetSystem(g.cfg.Path, raw); err != nil {
		return "", err
	}
	return raw, nil
}

// here is whether a device with pattern is home and on at t, local time.
func here(pattern string, t time.Time, days uint8) bool {
	h := float64(t.Hour()) + float64(t.Minute())/60
	weekday := t.Weekday() != time.Saturday && t.Weekday() != time.Sunday
	switch pattern {
	case "commute":
		return !(weekday && h >= 8 && h < 17.5)
	case "school":
		return !(weekday && h >= 8.5 && h < 15.5)
	case "evening":
		return h >= 17 && h < 23.5 || !weekday && h >= 10 && h < 23.5
	case "daytime":
		return h >= 7 && h < 23.5
	case "visitor":
		return days&(1<<uint(t.Weekday())) != 0 && h >= 14 && h < 20
	}
	return true
}

