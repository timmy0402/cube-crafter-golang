package solve

import (
	"slices"
	"time"
)

// Mean is a WCA average. When DNF is true, the average itself is a DNF and
// Duration is meaningless.
type Mean struct {
	Duration time.Duration // whole centiseconds
	DNF      bool
}

// AverageOf computes the WCA average of n attempts, such as an Ao5: the best
// and the worst are dropped, and the rest are averaged and rounded half up to
// the nearest centisecond. One DNF counts as the worst and is dropped; two or
// more make the average a DNF.
//
// attempts are most recent first, and only the first n count. ok is false when
// there are fewer than n attempts, which is no average at all rather than an
// average of what exists. It is also false when n is below 3, which leaves
// nothing after the best and the worst are dropped.
func AverageOf(attempts []Attempt, n int) (m Mean, ok bool) {
	if n < 3 || len(attempts) < n {
		return Mean{}, false
	}
	times := make([]time.Duration, 0, n)
	for _, a := range attempts[:n] {
		if t, ok := a.Effective(); ok {
			times = append(times, t)
		}
	}
	dnfs := n - len(times)
	if dnfs > 1 {
		return Mean{DNF: true}, true
	}
	var sum time.Duration
	for _, t := range times {
		sum += t
	}
	sum -= slices.Min(times)
	if dnfs == 0 {
		sum -= slices.Max(times) // with one DNF, the DNF is the worst and was never added
	}
	return Mean{Duration: roundedMean(sum, n-2)}, true
}

// roundedMean divides sum by count, rounded half up to a whole centisecond, as
// WCA regulation 9f1 rounds averages under 10 minutes. Longer averages are
// rounded to the centisecond too: the 9f2 rule that rounds them to whole
// seconds is not applied. sum must not be negative.
func roundedMean(sum time.Duration, count int) time.Duration {
	c := time.Duration(count) * Centisecond
	return (2*sum + c) / (2 * c) * Centisecond
}
