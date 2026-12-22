package generators

import (
	"math"
	"time"
)

// evening is where t falls in a home's day: 0 at 08:00 local time, 1 at
// 20:00, a sine between. Traffic, channel load and a radio's warmth all
// rise into the evening and fall away overnight.
func evening(t time.Time) float64 {
	h := float64(t.Hour()) + float64(t.Minute())/60
	return 0.5 + 0.5*math.Sin((h-14)/24*2*math.Pi)
}

func now(f func() time.Time) time.Time {
	if f == nil {
		return time.Now()
	}
	return f()
}
