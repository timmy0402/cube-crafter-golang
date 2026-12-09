package solve

import (
	"math"
	"time"
)

// secs turns seconds into a Duration of whole centiseconds, so a test can write
// 10.50 without float error reaching the result.
func secs(s float64) time.Duration {
	return time.Duration(math.Round(s*100)) * Centisecond
}

// done is a finished attempt of s seconds with no penalty.
func done(s float64) Attempt { return Attempt{Raw: secs(s)} }

// plus2At is an attempt stopped at s seconds with a +2, so it counts as s + 2.
func plus2At(s float64) Attempt { return Attempt{Raw: secs(s), Penalty: PenaltyPlus2} }

// dnf is a DNF attempt. Its raw time never counts.
func dnf() Attempt { return Attempt{Raw: secs(30), Penalty: PenaltyDNF} }

// times turns seconds into finished attempts with no penalty.
func times(ss ...float64) []Attempt {
	as := make([]Attempt, len(ss))
	for i, s := range ss {
		as[i] = done(s)
	}
	return as
}

// show prints a best for a test message: its duration, or "nil".
func show(d *time.Duration) string {
	if d == nil {
		return "nil"
	}
	return d.String()
}
