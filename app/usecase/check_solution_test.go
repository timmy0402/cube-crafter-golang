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

// Both texts are cleaned, so a move written in a usual way isn't refused.
func TestCheckSolutionCleansMoves(t *testing.T) {
	tests := []struct {
		name        string
		p           puzzle.Puzzle
		moves, want string
	}{
		{"square-1 as the Scrambler writes it", puzzle.Square1, "(-3,0) / (-1,0)", "(-3,0) / (-1,0)"},
		{"square-1 with spaces inside", puzzle.Square1, "(-3, 0) / (-1, 0)", "(-3,0) / (-1,0)"},
		{"square-1 with no spaces", puzzle.Square1, "(-3,0)/(-1,0)", "(-3,0) / (-1,0)"},
		{"square-1 with spaces anywhere", puzzle.Square1, " ( -3 , 0 )/ (-1,0) /", "(-3,0) / (-1,0) /"},
		{"square-1 on several lines", puzzle.Square1, "/(-3,0)/\n(-1,0)", "/ (-3,0) / (-1,0)"},
		{"square-1 with no slash between", puzzle.Square1, "(1,0)(2,0)//", "(1,0) (2,0) / /"},
		{"long dashes", puzzle.Megaminx, "R++ D\u2014 U\u2019\nR\u2014 D++ U", "R++ D-- U'\nR-- D++ U"},
		{"hyphens stay", puzzle.Megaminx, "R-- D++", "R-- D++"},
		{"only a square-1 is spaced again", puzzle.Clock, "UR3-  y2 (a, b)/", "UR3-  y2 (a, b)/"},
		{"empty", puzzle.Square1, "", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			checker := &fakeSolutionChecker{}
			// Once as the scramble, once as the solution.
			for _, in := range []CheckSolutionInput{
				{Puzzle: tt.p, Scramble: tt.moves},
				{Puzzle: tt.p, Solution: tt.moves},
			} {
				if _, err := NewCheckSolution(checker).Execute(t.Context(), in); err != nil {
					t.Fatal(err)
				}
				if got := checker.scramble + checker.solution; got != tt.want {
					t.Errorf("checked scramble %q and solution %q, want %q for the one given", checker.scramble, checker.solution, tt.want)
				}
			}
		})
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
