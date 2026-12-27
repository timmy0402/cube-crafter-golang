package usecase

import (
	"errors"
	"fmt"
	"testing"

	"cubecrafter/app/domain/puzzle"
)

// The curly apostrophes a phone types are made plain before the Scrambler sees
// them, and in the scramble that is shown.
func TestSolveScramble(t *testing.T) {
	src := &fakeSolutionSource{solution: "U2 R U'"}
	got, err := NewSolveScramble(src).Execute(t.Context(), puzzle.Skewb, "U R’ U‘")
	if err != nil {
		t.Fatal(err)
	}
	if want := (SolveScrambleResult{Scramble: "U R' U'", Solution: "U2 R U'"}); got != want {
		t.Errorf("result = %+v, want %+v", got, want)
	}
	if src.puzzle != puzzle.Skewb || src.scramble != "U R' U'" {
		t.Errorf("asked for %v, %q; want SKEWB, U R' U'", src.puzzle, src.scramble)
	}
}

func TestSolveScrambleErrors(t *testing.T) {
	for _, want := range []error{
		&MovesError{Detail: "move 3, Q, is unknown"},
		fmt.Errorf("scrambler: 503: %w", ErrScramblerUnavailable),
	} {
		src := &fakeSolutionSource{err: want}
		if _, err := NewSolveScramble(src).Execute(t.Context(), puzzle.Cube3, "R U Q"); !errors.Is(err, want) {
			t.Errorf("err = %v, want %v", err, want)
		}
	}
}
