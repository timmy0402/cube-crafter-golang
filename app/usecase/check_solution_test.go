package usecase

import (
	"errors"
	"fmt"
	"testing"

	"cubecrafter/app/domain/puzzle"
)

// The Scrambler gets both texts with plain apostrophes, each in its own place,
// and its answer comes back.
func TestCheckSolution(t *testing.T) {
	for _, solved := range []bool{true, false} {
		checker := &fakeSolutionChecker{solved: solved}
		got, err := NewCheckSolution(checker).Execute(t.Context(), CheckSolutionInput{
			Puzzle: puzzle.Megaminx, Scramble: "R++ D-- U’\nR-- D++ U", Solution: "U′ D-- R++ U‘",
		})
		if err != nil {
			t.Fatal(err)
		}
		if got != solved {
			t.Errorf("solved = %v, want %v", got, solved)
		}
		if checker.puzzle != puzzle.Megaminx || checker.scramble != "R++ D-- U'\nR-- D++ U" || checker.solution != "U' D-- R++ U'" {
			t.Errorf("checked %v, scramble %q, solution %q; want MEGA and both with plain apostrophes",
				checker.puzzle, checker.scramble, checker.solution)
		}
	}
}

func TestCheckSolutionErrors(t *testing.T) {
	in := CheckSolutionInput{Puzzle: puzzle.Cube3, Scramble: "R U Q", Solution: "U' R'"}

	checker := &fakeSolutionChecker{err: &MovesError{Detail: "move 3, Q, is unknown"}}
	_, err := NewCheckSolution(checker).Execute(t.Context(), in)
	if refused, ok := errors.AsType[*MovesError](err); !ok || refused.Detail != "move 3, Q, is unknown" {
		t.Errorf("err = %v, want the MovesError with its detail", err)
	}

	checker = &fakeSolutionChecker{err: fmt.Errorf("scrambler: 503: %w", ErrScramblerUnavailable)}
	if _, err := NewCheckSolution(checker).Execute(t.Context(), in); !errors.Is(err, ErrScramblerUnavailable) {
		t.Errorf("err = %v, want ErrScramblerUnavailable", err)
	}
}
