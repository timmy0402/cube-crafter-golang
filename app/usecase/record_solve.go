package usecase

import (
	"context"
	"time"

	"cubecrafter/app/domain/civil"
	"cubecrafter/app/domain/level"
	"cubecrafter/app/domain/puzzle"
	"cubecrafter/app/domain/solve"
)

// RecordSolve saves a solve from the timer, recomputes the user's bests, and
// enters the solve in the daily challenge when it is a daily one (the timer's
// Confirm).
type RecordSolve struct {
	tx TxManager
}

// NewRecordSolve returns the use case.
func NewRecordSolve(tx TxManager) *RecordSolve {
	return &RecordSolve{tx: tx}
}

// RecordSolveInput is the solve to save, and whose it is.
type RecordSolveInput struct {
	DiscordID int64
	Username  string
	Puzzle    puzzle.Puzzle
	Attempt   solve.Attempt // built with solve.NewAttempt
	// DailyDate is the date of the daily challenge the solve is an entry for:
	// the date of the scramble the timer was shown with, not the date at
	// Confirm, so a daily started just before midnight UTC counts for its own
	// day. Zero for a solve that isn't a daily one.
	DailyDate civil.Date
}

// NewBests says which personal bests a solve set.
type NewBests struct {
	Single, Ao5, Ao12 bool
}

// RecordSolveResult is what the timer shows once the solve is saved.
type RecordSolveResult struct {
	TimeID int64 // the saved solve's ID, as /time shows it
	New    NewBests
	// NewLevel is the level the solve's new best Ao12 reached. No level when it
	// reached none, or for a puzzle without levels.
	NewLevel level.Level
	// Ao5 and Ao12 are the averages of the latest 5 and 12 solves of the
	// puzzle, this one included. Each is nil when there are fewer solves.
	Ao5, Ao12 *solve.Mean
}

// Execute saves the solve, recomputes the user's bests for its puzzle, and,
// for a daily solve, enters it for in.DailyDate, all in one transaction. A
// second daily entry for the same date returns challenge.ErrAlreadyEntered,
// and nothing is written then, the solve included.
func (uc *RecordSolve) Execute(ctx context.Context, in RecordSolveInput) (RecordSolveResult, error) {
	var res RecordSolveResult
	err := uc.tx.WithTx(ctx, func(tx Store) error {
		// First, to lock the user's row: see UserRepo.
		u, err := tx.EnsureUser(ctx, in.DiscordID, in.Username)
		if err != nil {
			return err
		}
		timeID, err := tx.InsertSolveTime(ctx, u.ID, in.Puzzle, in.Attempt)
		if err != nil {
			return err
		}
		// The bests as they were, before recomputeBests overwrites them.
		before, err := tx.GetUserStat(ctx, u.ID, in.Puzzle)
		if err != nil {
			return err
		}
		history, err := recomputeBests(ctx, tx, u.ID, in.Puzzle)
		if err != nil {
			return err
		}
		if !in.DailyDate.IsZero() {
			if err := tx.InsertDailySolve(ctx, u.ID, in.DailyDate, in.Attempt); err != nil {
				return err
			}
		}
		res = RecordSolveResult{
			TimeID: timeID,
			Ao5:    average(history, 5),
			Ao12:   average(history, 12),
		}
		res.New = newBests(before, in.Attempt, res.Ao5, res.Ao12)
		if in.Puzzle == level.Puzzle && res.New.Ao12 {
			res.NewLevel = newLevel(before.Ao12, res.Ao12.Duration)
		}
		return nil
	})
	if err != nil {
		return RecordSolveResult{}, err
	}
	return res, nil
}

// newBests says which bests the solve a set, against the bests stored before
// it: its time is a new single, and the current averages are new average
// bests, when each is faster than the stored best or there was none. A DNF
// sets no single, and a DNF average no average best.
//
// It only decides which lines the timer shows: the bests written are always
// recomputed from the whole history (recomputeBests).
func newBests(before solve.PersonalBests, a solve.Attempt, ao5, ao12 *solve.Mean) NewBests {
	var nb NewBests
	if t, ok := a.Effective(); ok {
		nb.Single = faster(t, before.Single)
	}
	nb.Ao5 = ao5 != nil && !ao5.DNF && faster(ao5.Duration, before.Ao5)
	nb.Ao12 = ao12 != nil && !ao12.DNF && faster(ao12.Duration, before.Ao12)
	return nb
}

// newLevel returns the level of ao12, a new best Ao12, or no level when the
// best before it, which nil means wasn't set, already had that level.
func newLevel(before *time.Duration, ao12 time.Duration) level.Level {
	l := level.Of(&ao12)
	if l == level.Of(before) {
		return 0
	}
	return l
}

// faster reports whether t beats best, which nil means isn't set.
func faster(t time.Duration, best *time.Duration) bool {
	return best == nil || t < *best
}
