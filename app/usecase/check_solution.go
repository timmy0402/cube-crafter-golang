package usecase

import (
	"context"

	"cubecrafter/app/domain/puzzle"
)

// CheckSolution tells whether a user's solution solves a scramble (/check).
type CheckSolution struct {
	checker SolutionChecker
}

// NewCheckSolution returns the use case.
func NewCheckSolution(checker SolutionChecker) *CheckSolution {
	return &CheckSolution{checker: checker}
}

// CheckSolutionInput is a scramble of Puzzle and the moves done after it, both
// as the user typed them.
type CheckSolutionInput struct {
	Puzzle   puzzle.Puzzle
	Scramble string
	Solution string
}

// Execute reports whether the solution solves the scramble. It makes the
// apostrophes in both plain first, since the Scrambler refuses the curly ones
// phones type. Its errors are the SolutionChecker's.
func (uc *CheckSolution) Execute(ctx context.Context, in CheckSolutionInput) (solved bool, err error) {
	return uc.checker.Check(ctx, in.Puzzle, puzzle.CleanMoves(in.Scramble), puzzle.CleanMoves(in.Solution))
}
