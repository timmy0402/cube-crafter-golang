package solve

import "time"

// PersonalBests are a user's best single, Ao5 and Ao12 for one puzzle. A nil
// best has not been set yet.
type PersonalBests struct {
	Single, Ao5, Ao12 *time.Duration
}

// BestsFrom computes all three bests from a user's complete history for one
// puzzle, newest first like every history in this package. (The result is the
// same in either order: the windows are the same runs, read backwards.) The
// single is the fastest attempt that isn't a DNF. The Ao5 and Ao12 are the best
// averages over every run of 5 or 12 consecutive attempts; a DNF average never
// counts.
//
// This is the only way bests are derived: always from the whole history, never
// updated one solve at a time, so they can't drift from the solves they come
// from.
func BestsFrom(history []Attempt) PersonalBests {
	var b PersonalBests
	for _, a := range history {
		if t, ok := a.Effective(); ok && (b.Single == nil || t < *b.Single) {
			b.Single = new(t)
		}
	}
	b.Ao5 = bestAverage(history, 5)
	b.Ao12 = bestAverage(history, 12)
	return b
}

// bestAverage returns the best average of n over every window of n consecutive
// attempts, or nil when there is no window or every window is a DNF average.
func bestAverage(history []Attempt, n int) *time.Duration {
	var best *time.Duration
	for i := range len(history) - n + 1 {
		m, ok := AverageOf(history[i:i+n], n)
		if ok && !m.DNF && (best == nil || m.Duration < *best) {
			best = new(m.Duration)
		}
	}
	return best
}
