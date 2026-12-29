// Package level holds the 3x3 levels cubers describe themselves by: "sub-20"
// is averaging under 20 seconds.
package level

import (
	"iter"
	"slices"
	"time"

	"cubecrafter/app/domain/puzzle"
	"cubecrafter/app/domain/solve"
)

// Puzzle is the only puzzle with levels: the barriers are 3x3 times. 3x3
// one-handed and blindfolded are other puzzles, with no levels.
const Puzzle = puzzle.Cube3

// Level is the fastest barrier a user's best 3x3 Ao12 is under, in whole
// seconds: 20 is sub-20. The zero Level is no level yet. Get one from Of or
// Next.
type Level int

// barriers are the levels, slowest first. The steps get smaller because each
// second is harder to gain.
var barriers = [...]Level{60, 45, 30, 25, 20, 15, 12, 10, 9, 8, 7, 6, 5}

// All returns every level, slowest first.
func All() []Level { return slices.Clone(barriers[:]) }

// limit is the time an Ao12 has to be under.
func (l Level) limit() time.Duration { return time.Duration(l) * time.Second }

// Of returns the level of a user whose best Ao12 is ao12, or no level when it
// is nil or not under the slowest barrier. An Ao12 of exactly 20 seconds is
// not sub-20.
//
// The Ao12 decides rather than the single, which one lucky solve can set.
func Of(ao12 *time.Duration) Level {
	var l Level
	if ao12 == nil {
		return l
	}
	for _, b := range barriers {
		if *ao12 >= b.limit() {
			break
		}
		l = b
	}
	return l
}

// Next returns the level after l: the first one when l is no level yet. ok is
// false when l is the fastest.
func (l Level) Next() (next Level, ok bool) {
	i := slices.Index(barriers[:], l) + 1 // 0 for no level, which isn't in barriers
	if i == len(barriers) {
		return 0, false
	}
	return barriers[i], true
}

// BestOf returns the fastest of these levels that someone at l has reached: l
// itself when it is one of them, otherwise the closest slower one, since
// whoever is sub-20 is also sub-25. It returns no level when l is no level, or
// when each of them is faster than l.
func (l Level) BestOf(levels iter.Seq[Level]) Level {
	var best Level
	if l == 0 {
		return best
	}
	for b := range levels {
		if b >= l && (best == 0 || b < best) {
			best = b
		}
	}
	return best
}

// Gap returns how much faster than ao12 an Ao12 has to be to reach l. It
// counts to the last centisecond under the barrier, so it is never zero for a
// level ao12 hasn't reached.
func (l Level) Gap(ao12 time.Duration) time.Duration {
	return ao12 - (l.limit() - solve.Centisecond)
}
