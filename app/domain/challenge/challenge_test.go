package challenge

import (
	"slices"
	"testing"
	"time"
	_ "time/tzdata" // the zone database, so the test doesn't depend on the machine's

	"cubecrafter/app/domain/civil"
	"cubecrafter/app/domain/puzzle"
	"cubecrafter/app/domain/solve"
)

func TestDateFor(t *testing.T) {
	newYork, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatal(err)
	}
	tokyo, err := time.LoadLocation("Asia/Tokyo")
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name string
		t    time.Time
		want civil.Date
	}{
		{"midnight UTC starts the day", time.Date(2026, 12, 9, 0, 0, 0, 0, time.UTC), civil.Date{Year: 2026, Month: time.December, Day: 9}},
		{"the last instant before it", time.Date(2026, 12, 8, 23, 59, 59, 999999999, time.UTC), civil.Date{Year: 2026, Month: time.December, Day: 8}},
		// 23:30 on Dec 8 in New York is 04:30 on Dec 9 UTC.
		{"evening west of UTC is already tomorrow", time.Date(2026, 12, 8, 23, 30, 0, 0, newYork), civil.Date{Year: 2026, Month: time.December, Day: 9}},
		// 08:00 on Dec 9 in Tokyo is 23:00 on Dec 8 UTC.
		{"morning east of UTC is still yesterday", time.Date(2026, 12, 9, 8, 0, 0, 0, tokyo), civil.Date{Year: 2026, Month: time.December, Day: 8}},
	}
	for _, tt := range tests {
		if got := DateFor(tt.t); got != tt.want {
			t.Errorf("%s: DateFor(%v) = %v, want %v", tt.name, tt.t, got, tt.want)
		}
	}
}

func TestPuzzle(t *testing.T) {
	if Puzzle != puzzle.Cube3 {
		t.Errorf("Puzzle = %v, want 3x3", Puzzle)
	}
}

func TestRank(t *testing.T) {
	cs := func(n int) time.Duration { return time.Duration(n) * solve.Centisecond }
	standings := []Standing{
		{Username: "dee", Attempt: solve.Attempt{Raw: cs(900), Penalty: solve.PenaltyDNF}},
		{Username: "fay", Attempt: solve.Attempt{Raw: cs(1200)}},                             // ties with bob, listed second by name
		{Username: "cat", Attempt: solve.Attempt{Raw: cs(950), Penalty: solve.PenaltyPlus2}}, // counts as 11.50
		{Username: "amy", Attempt: solve.Attempt{Raw: cs(1100)}},
		{Username: "eve", Attempt: solve.Attempt{Raw: cs(800), Penalty: solve.PenaltyDNF}},
		{Username: "bob", Attempt: solve.Attempt{Raw: cs(1200)}},
	}
	Rank(standings)

	var got []string
	for _, s := range standings {
		got = append(got, s.Username)
	}
	want := []string{"amy", "cat", "bob", "fay", "eve", "dee"}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("Rank order = %v, want %v", got, want)
		}
	}

	Rank(nil) // must not panic
}

// Equal results share a place, and the next place counts everyone ahead.
func TestPlaces(t *testing.T) {
	cs := func(n int) time.Duration { return time.Duration(n) * solve.Centisecond }
	clean := func(n int) Standing { return Standing{Attempt: solve.Attempt{Raw: cs(n)}} }
	plus2 := func(n int) Standing {
		return Standing{Attempt: solve.Attempt{Raw: cs(n), Penalty: solve.PenaltyPlus2}}
	}
	dnf := func(n int) Standing {
		return Standing{Attempt: solve.Attempt{Raw: cs(n), Penalty: solve.PenaltyDNF}}
	}
	tests := []struct {
		name   string
		ranked []Standing
		want   []int
	}{
		{"nobody", nil, []int{}},
		{"no ties", []Standing{clean(1000), clean(1001), clean(1002)}, []int{1, 2, 3}},
		{"a tie for first", []Standing{clean(1000), clean(1000), clean(1100)}, []int{1, 1, 3}},
		{"three tied in the middle", []Standing{clean(900), clean(1000), clean(1000), clean(1000), clean(1100)}, []int{1, 2, 2, 2, 5}},
		{"a +2 ties by the time that counts", []Standing{clean(1100), plus2(900)}, []int{1, 1}},
		{"a DNF never ties a finished time", []Standing{clean(1000), dnf(1000)}, []int{1, 2}},
		{"DNFs tie by their stopped time", []Standing{clean(1000), dnf(900), dnf(900), dnf(950)}, []int{1, 2, 2, 4}},
	}
	for _, tt := range tests {
		if got := Places(tt.ranked); !slices.Equal(got, tt.want) {
			t.Errorf("%s: Places = %v, want %v", tt.name, got, tt.want)
		}
	}
}
