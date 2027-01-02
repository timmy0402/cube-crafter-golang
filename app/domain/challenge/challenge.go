// Package challenge holds the daily challenge: one 3x3 scramble per UTC day,
// one entry per user per day, and the order of a server's leaderboard.
package challenge

import (
	"cmp"
	"errors"
	"slices"
	"time"

	"cubecrafter/app/domain/civil"
	"cubecrafter/app/domain/level"
	"cubecrafter/app/domain/puzzle"
	"cubecrafter/app/domain/solve"
)

// Puzzle is the puzzle every daily challenge uses.
const Puzzle = puzzle.Cube3

// ErrAlreadyEntered means the user already has an entry for that day's
// challenge. A user gets one attempt per UTC day.
var ErrAlreadyEntered = errors.New("challenge: already entered today")

// DateFor returns the date of the challenge that is current at t: its UTC
// date. It is the only definition of "today" for the daily challenge, whatever
// the user's time zone.
func DateFor(t time.Time) civil.Date {
	return civil.DateOf(t.UTC())
}

// Daily is the challenge for one UTC day.
type Daily struct {
	Date     civil.Date
	Puzzle   puzzle.Puzzle
	Scramble string
	Image    string // base64 PNG from the Scrambler
}

// Entry is one user's attempt at a day's challenge.
type Entry struct {
	UserID  int64
	Date    civil.Date
	Attempt solve.Attempt
}

// Standing is one row of a server's leaderboard for a day.
type Standing struct {
	Username string
	Attempt  solve.Attempt
	Level    level.Level // the user's level now, whatever the day of the entry
}

// Rank sorts standings into leaderboard order: finished attempts first, fastest
// effective time (with any +2) first, then DNFs by their stopped time. Equal
// results are listed by username, so the order is the same every time; Places
// gives them the same place.
func Rank(standings []Standing) {
	slices.SortStableFunc(standings, func(a, b Standing) int {
		return cmp.Or(compareResults(a.Attempt, b.Attempt), cmp.Compare(a.Username, b.Username))
	})
}

// Places returns the place of each standing in a list that Rank has sorted.
// Equal results share a place, and the next one counts everyone ahead of it:
// 1, 1, 3.
func Places(ranked []Standing) []int {
	places := make([]int, len(ranked))
	for i := range ranked {
		if i > 0 && compareResults(ranked[i-1].Attempt, ranked[i].Attempt) == 0 {
			places[i] = places[i-1]
		} else {
			places[i] = i + 1
		}
	}
	return places
}

// compareResults compares two attempts as a leaderboard ranks them: negative
// when a is ahead of b, 0 when they are equal.
func compareResults(a, b solve.Attempt) int {
	ta, finishedA := a.Effective()
	tb, finishedB := b.Effective()
	switch {
	case finishedA && finishedB:
		return cmp.Compare(ta, tb)
	case finishedA:
		return -1
	case finishedB:
		return 1
	}
	return cmp.Compare(a.Raw, b.Raw)
}
