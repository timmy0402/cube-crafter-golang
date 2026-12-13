package usecase

import (
	"context"

	"cubecrafter/app/domain/puzzle"
)

// GetScramble gives one scramble of a puzzle with its picture (/scramble).
type GetScramble struct {
	source ScrambleSource
}

// NewGetScramble returns the use case.
func NewGetScramble(source ScrambleSource) *GetScramble {
	return &GetScramble{source: source}
}

// Execute returns a scramble of p. Its error wraps ErrScramblerUnavailable
// when the Scrambler fails.
func (uc *GetScramble) Execute(ctx context.Context, p puzzle.Puzzle) (Scramble, error) {
	return uc.source.One(ctx, p)
}

// GetSessions gives several scrambles of one puzzle (/sessions).
type GetSessions struct {
	source ScrambleSource
}

// NewGetSessions returns the use case.
func NewGetSessions(source ScrambleSource) *GetSessions {
	return &GetSessions{source: source}
}

// Execute returns n scrambles of p. It refuses with an error from
// p.CheckSessions (puzzle.ErrNoSessions, ErrTooFewScrambles or
// ErrTooManyScrambles) before asking the Scrambler, and its other errors wrap
// ErrScramblerUnavailable.
func (uc *GetSessions) Execute(ctx context.Context, p puzzle.Puzzle, n int) ([]string, error) {
	if err := p.CheckSessions(n); err != nil {
		return nil, err
	}
	return uc.source.Many(ctx, p, n)
}
