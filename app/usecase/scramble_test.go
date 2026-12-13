package usecase

import (
	"errors"
	"fmt"
	"slices"
	"testing"

	"cubecrafter/app/domain/puzzle"
)

func TestGetScramble(t *testing.T) {
	src := &fakeScrambleSource{scramble: Scramble{Text: "R U R'", Image: "iVBOR"}}
	got, err := NewGetScramble(src).Execute(t.Context(), puzzle.Pyraminx)
	if err != nil {
		t.Fatal(err)
	}
	if got != src.scramble {
		t.Errorf("scramble = %+v, want %+v", got, src.scramble)
	}
	if src.puzzle != puzzle.Pyraminx {
		t.Errorf("asked for %v, want PYRA", src.puzzle)
	}
}

func TestGetScrambleUnavailable(t *testing.T) {
	src := &fakeScrambleSource{err: fmt.Errorf("scrambler: 503: %w", ErrScramblerUnavailable)}
	if _, err := NewGetScramble(src).Execute(t.Context(), puzzle.Cube3); !errors.Is(err, ErrScramblerUnavailable) {
		t.Errorf("err = %v, want ErrScramblerUnavailable", err)
	}
}

func TestGetSessions(t *testing.T) {
	src := &fakeScrambleSource{scrambles: []string{"R U", "F2 D'", "L B"}}
	got, err := NewGetSessions(src).Execute(t.Context(), puzzle.Cube2, 3)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(got, src.scrambles) {
		t.Errorf("scrambles = %q, want %q", got, src.scrambles)
	}
	if src.puzzle != puzzle.Cube2 || src.countN != 3 {
		t.Errorf("asked for %d of %v, want 3 of 2x2", src.countN, src.puzzle)
	}
}

// A count the puzzle doesn't allow is refused before the Scrambler is asked.
func TestGetSessionsRefused(t *testing.T) {
	tests := []struct {
		name string
		p    puzzle.Puzzle
		n    int
		want error
	}{
		{"over the cap", puzzle.Cube7, 6, puzzle.ErrTooManyScrambles},
		{"zero", puzzle.Cube3, 0, puzzle.ErrTooFewScrambles},
		{"not offered", puzzle.Clock, 1, puzzle.ErrNoSessions},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			src := &fakeScrambleSource{scrambles: []string{"R"}}
			_, err := NewGetSessions(src).Execute(t.Context(), tt.p, tt.n)
			if !errors.Is(err, tt.want) {
				t.Fatalf("err = %v, want %v", err, tt.want)
			}
			if src.calls != 0 {
				t.Errorf("the Scrambler was asked %d times, want 0", src.calls)
			}
		})
	}
}

func TestGetSessionsUnavailable(t *testing.T) {
	src := &fakeScrambleSource{err: fmt.Errorf("scrambler: timeout: %w", ErrScramblerUnavailable)}
	if _, err := NewGetSessions(src).Execute(t.Context(), puzzle.Cube3, 5); !errors.Is(err, ErrScramblerUnavailable) {
		t.Errorf("err = %v, want ErrScramblerUnavailable", err)
	}
}
