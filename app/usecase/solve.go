package usecase

import (
	"context"
	"errors"

	"cubecrafter/app/domain/puzzle"
	"cubecrafter/app/domain/solve"
)

// Errors a solve use case returns for a solve the user can't change. They are
// returned from inside the transaction, so it rolls back.
var (
	ErrSolveNotFound = errors.New("usecase: no solve with this id")
	ErrNotYourSolve  = errors.New("usecase: the solve belongs to another user")
)

// ownedSolve returns the solve timeID and its puzzle, provided it belongs to
// the user userID.
func ownedSolve(ctx context.Context, tx Store, userID, timeID int64) (solve.Attempt, puzzle.Puzzle, error) {
	a, owner, p, ok, err := tx.GetSolveTime(ctx, timeID)
	switch {
	case err != nil:
		return solve.Attempt{}, 0, err
	case !ok:
		return solve.Attempt{}, 0, ErrSolveNotFound
	case owner != userID:
		return solve.Attempt{}, 0, ErrNotYourSolve
	}
	return a, p, nil
}

// recomputeBests writes the user's bests for puzzle p, computed from their
// whole history, and returns that history, newest first. A write that changes
// a solve calls it in the same transaction, after the change.
func recomputeBests(ctx context.Context, tx Store, userID int64, p puzzle.Puzzle) ([]solve.Attempt, error) {
	history, err := tx.AllSolveTimes(ctx, userID, p)
	if err != nil {
		return nil, err
	}
	return history, tx.UpsertUserStat(ctx, userID, p, solve.BestsFrom(history))
}
