package usecase

import (
	"slices"
	"testing"

	"cubecrafter/app/domain/puzzle"
	"cubecrafter/app/domain/solve"
)

func TestShowPersonalBestsUnknownUser(t *testing.T) {
	s := newFakeStore()
	got, err := NewShowPersonalBests(s, s).Execute(t.Context(), 500, puzzle.Cube3)
	if err != nil {
		t.Fatal(err)
	}
	if got.Registered || got.Bests != (solve.PersonalBests{}) {
		t.Errorf("result = %+v, want empty and not registered", got)
	}
}

func TestShowPersonalBestsNoRow(t *testing.T) {
	s := newFakeStore()
	s.addUser(500, "cuber")
	got, err := NewShowPersonalBests(s, s).Execute(t.Context(), 500, puzzle.Cube3)
	if err != nil {
		t.Fatal(err)
	}
	if !got.Registered || got.Bests != (solve.PersonalBests{}) {
		t.Errorf("result = %+v, want registered with no bests", got)
	}
}

// The stored bests are shown as they are: reading them recomputes nothing,
// even when the history would give a different best.
func TestShowPersonalBestsStored(t *testing.T) {
	s := newFakeStore()
	u := s.addUser(500, "cuber")
	s.addSolve(u.ID, puzzle.Cube3, 8, solve.PenaltyNone)
	stored := solve.PersonalBests{Single: new(secs(9)), Ao5: new(secs(11.5))}
	s.stats[statKey{u.ID, puzzle.Cube3}] = stored

	got, err := NewShowPersonalBests(s, s).Execute(t.Context(), 500, puzzle.Cube3)
	if err != nil {
		t.Fatal(err)
	}
	if show(got.Bests.Single) != "9s" || show(got.Bests.Ao5) != "11.5s" || got.Bests.Ao12 != nil {
		t.Errorf("bests = %s / %s / %s, want the stored 9s / 11.5s / nil",
			show(got.Bests.Single), show(got.Bests.Ao5), show(got.Bests.Ao12))
	}
	if !slices.Equal(s.calls, []string{"GetUser", "GetUserStat"}) {
		t.Errorf("calls = %v, want GetUser then GetUserStat only", s.calls)
	}
}
