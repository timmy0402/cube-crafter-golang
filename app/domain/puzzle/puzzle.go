// Package puzzle holds the 14 puzzles the bot supports: how each is stored and
// offered in commands, its WCA event ID, and how many scrambles /sessions
// gives for it.
package puzzle

import (
	"errors"
	"fmt"
)

// Puzzle is one of the supported puzzles. The zero value is not a puzzle.
//
// Some are WCA events rather than puzzles of their own: one-handed and
// blindfolded solves are done on a 3x3, but have their own scrambles, times and
// bests.
type Puzzle uint8

// The puzzles, in the order the commands offer them.
const (
	Cube2 Puzzle = iota + 1
	Cube3
	Cube4
	Cube5
	Cube6
	Cube7
	Pyraminx
	Square1
	Megaminx
	Skewb
	Clock
	FTO      // the Face Turning Octahedron
	Cube3OH  // 3x3, one-handed
	Cube3BLD // 3x3, blindfolded
)

// last is the puzzle with the highest number, the last one in infos.
const last = Puzzle(len(infos) - 1)

// ErrUnknown is returned by Parse for a key that names no puzzle.
var ErrUnknown = errors.New("puzzle: unknown puzzle")

// Errors CheckSessions returns.
var (
	// ErrNoSessions is returned for a puzzle /sessions doesn't offer.
	ErrNoSessions = errors.New("puzzle: /sessions doesn't offer this puzzle")
	// ErrTooManyScrambles is returned for more scrambles than one /sessions
	// gives for the puzzle.
	ErrTooManyScrambles = errors.New("puzzle: more scrambles than one message holds")
	// ErrTooFewScrambles is returned for fewer than one scramble.
	ErrTooFewScrambles = errors.New("puzzle: at least one scramble is needed")
)

type info struct {
	key     string // stored in puzzle_type, and the command option value
	name    string // the label shown in command choices
	eventID string // the WCA's ID, which the Scrambler API names puzzles by
	// sessionsCap is the most scrambles one /sessions gives: bigger cubes have
	// longer scrambles, so fewer fit in Discord's 2,000-character message.
	// 0 means /sessions doesn't offer the puzzle.
	sessionsCap int
}

// infos is indexed by Puzzle. Index 0, the zero value, has no info.
var infos = [...]info{
	Cube2:    {"2x2", "2x2", "222", 10},
	Cube3:    {"3x3", "3x3", "333", 10},
	Cube4:    {"4x4", "4x4", "444", 10},
	Cube5:    {"5x5", "5x5", "555", 7},
	Cube6:    {"6x6", "6x6", "666", 6},
	Cube7:    {"7x7", "7x7", "777", 5},
	Pyraminx: {"PYRA", "pyraminx", "pyram", 0},
	Square1:  {"SQ1", "square1", "sq1", 0},
	Megaminx: {"MEGA", "megaminx", "minx", 0},
	Skewb:    {"SKEWB", "skewb", "skewb", 0},
	Clock:    {"CLOCK", "clock", "clock", 0},
	FTO:      {"FTO", "FTO", "fto", 0},
	Cube3OH:  {"3x3OH", "3x3 one-handed", "333oh", 0},
	Cube3BLD: {"3x3BLD", "3x3 blindfolded", "333bf", 0},
}

// All returns every puzzle, in the order the commands offer them.
func All() []Puzzle {
	all := make([]Puzzle, 0, len(infos)-1)
	for p := Cube2; p <= last; p++ {
		all = append(all, p)
	}
	return all
}

// Parse returns the puzzle whose key is key, such as "3x3" or "PYRA".
func Parse(key string) (Puzzle, error) {
	for p := Cube2; p <= last; p++ {
		if infos[p].key == key {
			return p, nil
		}
	}
	return 0, fmt.Errorf("%w %q", ErrUnknown, key)
}

func (p Puzzle) info() info {
	if p < Cube2 || p > last {
		return info{}
	}
	return infos[p]
}

// Key returns the puzzle as it is stored in puzzle_type and sent as a command
// option value, such as "3x3" or "PYRA". It is empty for an invalid Puzzle.
func (p Puzzle) Key() string { return p.info().key }

// Name returns the label shown for the puzzle in command choices, such as
// "pyraminx".
func (p Puzzle) Name() string { return p.info().name }

// EventID returns the puzzle's WCA event ID, such as "333" or "minx". It is
// empty for an invalid Puzzle.
func (p Puzzle) EventID() string { return p.info().eventID }

// IsNxN reports whether the puzzle is one of the cubes, 2x2 to 7x7.
func (p Puzzle) IsNxN() bool { return p >= Cube2 && p <= Cube7 }

// HasSolver reports whether the Scrambler can solve scrambles of the puzzle.
func (p Puzzle) HasSolver() bool {
	switch p {
	case Cube2, Cube3, Pyraminx, Skewb:
		return true
	}
	return false
}

// SessionsCap returns the most scrambles one /sessions may give for the
// puzzle, or 0 if /sessions doesn't offer it.
func (p Puzzle) SessionsCap() int { return p.info().sessionsCap }

// CheckSessions reports whether one /sessions may give n scrambles of the
// puzzle: ErrNoSessions if it doesn't offer the puzzle, ErrTooFewScrambles for
// n below 1, ErrTooManyScrambles for n above SessionsCap.
func (p Puzzle) CheckSessions(n int) error {
	limit := p.SessionsCap()
	switch {
	case limit == 0:
		return fmt.Errorf("%w: %v", ErrNoSessions, p)
	case n < 1:
		return fmt.Errorf("%w: asked for %d", ErrTooFewScrambles, n)
	case n > limit:
		return fmt.Errorf("%w: %v allows %d, asked for %d", ErrTooManyScrambles, p, limit, n)
	}
	return nil
}

// MaxSessionsCap returns the largest SessionsCap of any puzzle: the most
// scrambles one /sessions can give.
func MaxSessionsCap() int {
	most := 0
	for _, p := range All() {
		most = max(most, p.SessionsCap())
	}
	return most
}

// String returns the puzzle's key, or "Puzzle(n)" for an invalid Puzzle.
func (p Puzzle) String() string {
	if k := p.Key(); k != "" {
		return k
	}
	return fmt.Sprintf("Puzzle(%d)", uint8(p))
}
