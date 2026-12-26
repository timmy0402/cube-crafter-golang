package usecase

import (
	"context"

	"cubecrafter/app/domain/puzzle"
)

// SolveScramble finds a solution for a scramble the user gives (/solve).
type SolveScramble struct {
	source SolutionSource
}

// NewSolveScramble returns the use case.
func NewSolveScramble(source SolutionSource) *SolveScramble {
	return &SolveScramble{source: source}
}

// SolveScrambleResult is a scramble and moves that solve it.
type SolveScrambleResult struct {
	Scramble string // the scramble as it was solved, after puzzle.CleanMoves
	Solution string // empty when the scramble leaves the puzzle solved already
}

// Execute solves a scramble of p, a puzzle with HasSolver. A scramble the
// Scrambler refuses, such as one with a typo, is a *MovesError; any other error
// wraps ErrScramblerUnavailable.
func (uc *SolveScramble) Execute(ctx context.Context, p puzzle.Puzzle, scramble string) (SolveScrambleResult, error) {
	scramble = puzzle.CleanMoves(scramble)
	solution, err := uc.source.Solution(ctx, p, scramble)
	if err != nil {
		return SolveScrambleResult{}, err
	}
	return SolveScrambleResult{Scramble: scramble, Solution: solution}, nil
}
