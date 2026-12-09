// Package solve holds the WCA rules for recorded solves: penalties, the +2
// guards, trimmed averages and personal bests.
//
// Every time is a whole number of centiseconds, the precision of the integer
// columns it is stored in, so nothing is rounded on the way to the database.
// Every list of attempts is newest first, so the list that gives the current
// Ao5 to AverageOf also gives the bests to BestsFrom.
package solve

import (
	"errors"
	"fmt"
	"time"
)

// Centisecond is the precision of every time: a stored time is a whole number
// of them, so the database stores time / Centisecond.
const Centisecond = 10 * time.Millisecond

// plus2 is the time a +2 penalty adds.
const plus2 = 2 * time.Second

var (
	ErrAlreadyPlus2 = errors.New("solve: already has a +2")
	ErrPlus2OnDNF   = errors.New("solve: a DNF can't take a +2")
	ErrNegativeTime = errors.New("solve: negative time")
)

// Attempt is one solve. Raw is the time as stopped and never includes a +2:
// Effective adds it, so a penalty can always be taken off again without losing
// the time.
type Attempt struct {
	ID      int64         // solve_times.time_id, 0 until stored
	Raw     time.Duration // whole centiseconds, see NewAttempt
	Penalty Penalty
	At      time.Time // when it was solved, zero until stored
}

// NewAttempt returns an attempt with the time as stopped, truncated to whole
// centiseconds, as WCA regulation 9f1 truncates a single under 10 minutes.
// Longer times keep their centiseconds too: the 9f2 rule that truncates them
// to whole seconds is not applied. It fails for a negative time or an invalid
// penalty, neither of which the database accepts.
func NewAttempt(raw time.Duration, p Penalty) (Attempt, error) {
	if raw < 0 {
		return Attempt{}, fmt.Errorf("%w: %v", ErrNegativeTime, raw)
	}
	if !p.valid() {
		return Attempt{}, fmt.Errorf("%w %v", ErrUnknownPenalty, p)
	}
	return Attempt{Raw: raw.Truncate(Centisecond), Penalty: p}, nil
}

// Effective returns the time that counts: Raw, plus two seconds for a +2. ok is
// false for a DNF, which has no time that counts.
func (a Attempt) Effective() (d time.Duration, ok bool) {
	switch a.Penalty {
	case PenaltyDNF:
		return 0, false
	case PenaltyPlus2:
		return a.Raw + plus2, true
	}
	return a.Raw, true
}

// WithPlus2 returns a with a +2, as /adjust_time applies it. A solve takes at
// most one +2, and a DNF takes none: it has no time to add to. On an error, a
// is returned unchanged.
func (a Attempt) WithPlus2() (Attempt, error) {
	switch a.Penalty {
	case PenaltyPlus2:
		return a, ErrAlreadyPlus2
	case PenaltyDNF:
		return a, ErrPlus2OnDNF
	}
	a.Penalty = PenaltyPlus2
	return a, nil
}

// WithDNF returns a marked as a DNF, as /adjust_time applies it. It replaces a
// +2, keeps Raw, and leaves a DNF as it is.
func (a Attempt) WithDNF() Attempt {
	a.Penalty = PenaltyDNF
	return a
}
