package usecase

import "context"

// DeleteSolve deletes one of a user's solves and recomputes their bests
// (/delete_time).
type DeleteSolve struct {
	tx TxManager
}

// NewDeleteSolve returns the use case.
func NewDeleteSolve(tx TxManager) *DeleteSolve {
	return &DeleteSolve{tx: tx}
}

// DeleteSolveInput names the solve and the user asking to delete it.
type DeleteSolveInput struct {
	DiscordID int64
	Username  string
	TimeID    int64
}

// Execute deletes the solve and recomputes the user's bests for its puzzle, in
// one transaction. It returns ErrSolveNotFound if there is no such solve, and
// ErrNotYourSolve if it belongs to someone else; nothing is written then.
func (uc *DeleteSolve) Execute(ctx context.Context, in DeleteSolveInput) error {
	return uc.tx.WithTx(ctx, func(tx Store) error {
		// First, to lock the user's row: see UserRepo.
		u, err := tx.EnsureUser(ctx, in.DiscordID, in.Username)
		if err != nil {
			return err
		}
		_, p, err := ownedSolve(ctx, tx, u.ID, in.TimeID)
		if err != nil {
			return err
		}
		if err := tx.DeleteSolveTime(ctx, in.TimeID); err != nil {
			return err
		}
		_, err = recomputeBests(ctx, tx, u.ID, p)
		return err
	})
}
