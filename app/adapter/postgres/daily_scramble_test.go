package postgres

import (
	"testing"
	"time"

	"cubecrafter/app/domain/challenge"
	"cubecrafter/app/domain/civil"
)

func TestDailyScramble(t *testing.T) {
	c := newTestClient(t)
	day := civil.Date{Year: 2026, Month: time.December, Day: 8}

	if _, ok, err := c.GetDailyScramble(t.Context(), day); err != nil || ok {
		t.Fatalf("GetDailyScramble before insert = ok %v, err %v; want ok false", ok, err)
	}

	daily := challenge.Daily{Date: day, Puzzle: challenge.Puzzle, Scramble: "R U R' U'", Image: "iVBORw0KGgo="}
	inserted, err := c.InsertDailyScramble(t.Context(), daily)
	if err != nil || !inserted {
		t.Fatalf("InsertDailyScramble = %v, %v; want inserted", inserted, err)
	}
	got, ok, err := c.GetDailyScramble(t.Context(), day)
	if err != nil || !ok || got != daily {
		t.Fatalf("GetDailyScramble = %+v, %v, %v; want %+v", got, ok, err, daily)
	}

	// A second scramble for the same day changes nothing.
	other := daily
	other.Scramble = "F R U"
	inserted, err = c.InsertDailyScramble(t.Context(), other)
	if err != nil || inserted {
		t.Fatalf("second InsertDailyScramble = %v, %v; want not inserted, no error", inserted, err)
	}
	if got, _, _ := c.GetDailyScramble(t.Context(), day); got != daily {
		t.Fatalf("after second insert = %+v, want the first %+v", got, daily)
	}

	// The next day is its own row.
	next := civil.Date{Year: 2026, Month: time.December, Day: 9}
	if _, ok, _ := c.GetDailyScramble(t.Context(), next); ok {
		t.Fatal("GetDailyScramble found a scramble for the next day")
	}
}
