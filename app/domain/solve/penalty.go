package solve

import (
	"errors"
	"fmt"
	"slices"
)

// Penalty is a solve's WCA result status.
type Penalty uint8

const (
	PenaltyNone  Penalty = iota // no penalty, stored as "Completed"
	PenaltyPlus2                // two seconds added, stored as "+2"
	PenaltyDNF                  // did not finish, stored as "DNF"
)

// ErrUnknownPenalty is returned for a penalty that is none of the three.
var ErrUnknownPenalty = errors.New("solve: unknown penalty")

// penaltyNames is indexed by Penalty.
var penaltyNames = [...]string{
	PenaltyNone:  "Completed",
	PenaltyPlus2: "+2",
	PenaltyDNF:   "DNF",
}

func (p Penalty) valid() bool { return p <= PenaltyDNF }

// String returns the text the penalty columns store: "Completed", "+2" or
// "DNF". An invalid Penalty gives "Penalty(n)".
func (p Penalty) String() string {
	if !p.valid() {
		return fmt.Sprintf("Penalty(%d)", uint8(p))
	}
	return penaltyNames[p]
}

// ParsePenalty returns the penalty stored as s. It is strict: s must be one of
// "Completed", "+2" and "DNF".
func ParsePenalty(s string) (Penalty, error) {
	if i := slices.Index(penaltyNames[:], s); i >= 0 {
		return Penalty(i), nil
	}
	return 0, fmt.Errorf("%w %q", ErrUnknownPenalty, s)
}
