package usecase

import (
	"context"
	"strings"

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

// Execute reports whether the solution solves the scramble. It first writes
// both the way the Scrambler reads them (see checkableMoves). Its errors are the
// SolutionChecker's.
func (uc *CheckSolution) Execute(ctx context.Context, in CheckSolutionInput) (solved bool, err error) {
	return uc.checker.Check(ctx, in.Puzzle, checkableMoves(in.Puzzle, in.Scramble), checkableMoves(in.Puzzle, in.Solution))
}

// checkableMoves returns moves of p as a user typed them, written the way the
// Scrambler reads them: with plain apostrophes, with "--" where a phone made it
// a long dash (a megaminx's "R--"), and with a Square-1's spacing. It doesn't
// check them.
func checkableMoves(p puzzle.Puzzle, moves string) string {
	moves = strings.ReplaceAll(puzzle.CleanMoves(moves), "\u2014", "--")
	if p == puzzle.Square1 {
		moves = spaceSquare1(moves)
	}
	return moves
}

// square1Separators puts a space between two Square-1 moves with none left
// between them.
var square1Separators = strings.NewReplacer("/", " / ", ")(", ") (")

// spaceSquare1 returns Square-1 moves with one space between moves and none
// inside one: "(-3, 0)/(-1, 0)" becomes "(-3,0) / (-1,0)". The Scrambler takes
// every space for the end of a move, but people write them in any of these ways.
func spaceSquare1(moves string) string {
	together := strings.Join(strings.Fields(moves), "")
	return strings.Join(strings.Fields(square1Separators.Replace(together)), " ")
}
