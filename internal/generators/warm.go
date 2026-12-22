package generators

import (
	"fmt"
	"math/rand" //nolint:gosec // behavior randomness, not security
	"time"

	"github.com/ispx-limited/cpe-labs/internal/paramtree"
)

// WarmStart runs a device's generators from from to to on a simulated
// clock, each at its own interval, and calls each at every step. A device
// started this way has counters, gauges and their daily curves as if it
// had been running all that time, and each can record what it would have
// reported along the way.
func WarmStart(tree *paramtree.Tree, cfgs []paramtree.GeneratorConfig, rng *rand.Rand, from, to time.Time, step time.Duration, each func(time.Time)) error {
	clock := from
	at := func() time.Time { return clock }
	type due struct {
		gen   Generator
		every time.Duration
		next  time.Time
	}
	var gens []*due
	for _, c := range cfgs {
		g, err := fromConfigAt(c, at)
		if err != nil {
			return err
		}
		gens = append(gens, &due{gen: g, every: c.Interval, next: from})
	}
	for ; !clock.After(to); clock = clock.Add(step) {
		for _, d := range gens {
			for !d.next.After(clock) {
				if _, err := d.gen.Tick(tree, rng); err != nil {
					return fmt.Errorf("generator %q: %w", d.gen.Path(), err)
				}
				d.next = d.next.Add(d.every)
			}
		}
		if each != nil {
			each(clock)
		}
	}
	return nil
}

// fromConfigAt is FromConfig on the clock at.
func fromConfigAt(cfg paramtree.GeneratorConfig, at func() time.Time) (Generator, error) {
	switch cfg.Type {
	case "counter":
		return NewCounter(CounterConfig{Path: cfg.Path, Min: cfg.Counter.Min, Max: cfg.Counter.Max, Step: cfg.Counter.Step,
			Jitter: cfg.Counter.Jitter, Ceiling: cfg.Counter.Ceiling, Daily: cfg.Counter.Daily, Vary: cfg.Counter.Vary, Now: at})
	case "drift":
		return NewDrift(DriftConfig{Path: cfg.Path, Min: cfg.Drift.Min, Max: cfg.Drift.Max, StepMax: cfg.Drift.StepMax,
			Center: cfg.Drift.Center, Pull: cfg.Drift.Pull, Daily: cfg.Drift.Daily, Vary: cfg.Drift.Vary, Now: at})
	case "presence":
		return NewPresence(PresenceConfig{Path: cfg.Path, Pattern: cfg.Presence.Pattern, Share: cfg.Presence.Share, Group: cfg.Presence.Group, Now: at})
	case "uptime":
		return NewTimestamp(TimestampConfig{Path: cfg.Path, Kind: TimestampUptime, Now: at})
	case "wallclock":
		return NewTimestamp(TimestampConfig{Path: cfg.Path, Kind: TimestampWallclock, Now: at})
	}
	return FromConfig(cfg)
}
