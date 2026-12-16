package usecase

import (
	"context"
	"fmt"

	"cubecrafter/app/domain/solve"
)

// AdjustOp is the penalty /adjust_time adds to a solve.
type AdjustOp uint8

const (
	AdjustPlus2 AdjustOp = iota + 1 // add a +2
	AdjustDNF                       // mark it as a DNF
)

// apply returns a with the penalty added. A +2 goes through the domain's
// guards, so a solve takes one +2 at most, and a DNF takes none.
func (op AdjustOp) apply(a solve.Attempt) (solve.Attempt, error) {
	switch op {
	case AdjustPlus2:
		return a.WithPlus2()
	case AdjustDNF:
		return a.WithDNF(), nil
	}
	return a, fmt.Errorf("usecase: unknown adjustment %d", op)
}

// AdjustSolve adds a penalty to one of a user's solves and recomputes their
// bests (/adjust_time).
type AdjustSolve struct {
	tx TxManager
}

// NewAdjustSolve returns the use case.
func NewAdjustSolve(tx TxManager) *AdjustSolve {
	return &AdjustSolve{tx: tx}
}

// AdjustSolveInput names the solve, the user asking to change it, and the
// change.
type AdjustSolveInput struct {
	DiscordID int64
	Username  string
	TimeID    int64
	Op        AdjustOp
}

// AdjustSolveResult is the solve before and after the change.
type AdjustSolveResult struct {
	Before, After solve.Attempt
}

// Execute changes the solve's penalty and recomputes the user's bests for its
// puzzle, in one transaction. Besides ErrSolveNotFound and ErrNotYourSolve, it
// returns solve.ErrAlreadyPlus2 or solve.ErrPlus2OnDNF for a +2 the solve
// can't take. Nothing is written when it returns an error.
func (uc *AdjustSolve) Execute(ctx context.Context, in AdjustSolveInput) (AdjustSolveResult, error) {
	var res AdjustSolveResult
	err := uc.tx.WithTx(ctx, func(tx Store) error {
		// First, to lock the user's row: see UserRepo.
		u, err := tx.EnsureUser(ctx, in.DiscordID, in.Username)
		if err != nil {
			return err
		}
		before, p, err := ownedSolve(ctx, tx, u.ID, in.TimeID)
		if err != nil {
			return err
		}
		after, err := in.Op.apply(before)
		if err != nil {
			return err
		}
		if err := tx.UpdateSolveTime(ctx, in.TimeID, after); err != nil {
			return err
		}
		if _, err := recomputeBests(ctx, tx, u.ID, p); err != nil {
			return err
		}
		res = AdjustSolveResult{Before: before, After: after}
		return nil
	})
	if err != nil {
		return AdjustSolveResult{}, err
	}
	return res, nil
}
