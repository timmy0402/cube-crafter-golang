package usecase

import (
	"context"

	"cubecrafter/app/domain/puzzle"
	"cubecrafter/app/domain/solve"
)

// historyLength is how many recent solves /time shows: enough for an Ao12.
const historyLength = 15

// SolveHistory reads a user's latest solves of one puzzle and their current
// averages (/time).
type SolveHistory struct {
	users  UserRepo
	solves SolveRepo
}

// NewSolveHistory returns the use case.
func NewSolveHistory(users UserRepo, solves SolveRepo) *SolveHistory {
	return &SolveHistory{users: users, solves: solves}
}

// SolveHistoryResult is what /time shows.
type SolveHistoryResult struct {
	// Registered is false when the user has no row, so has never recorded a
	// solve. The rest is then empty.
	Registered bool
	// Attempts are the latest solves, newest first, at most 15.
	Attempts []solve.Attempt
	// Ao5 and Ao12 are the averages of the latest 5 and 12 solves. Each is
	// nil when there are fewer solves than that.
	Ao5, Ao12 *solve.Mean
}

// Execute reads the history of the user with this Discord ID for puzzle p.
func (uc *SolveHistory) Execute(ctx context.Context, discordID int64, p puzzle.Puzzle) (SolveHistoryResult, error) {
	u, ok, err := uc.users.GetUser(ctx, discordID)
	if err != nil || !ok {
		return SolveHistoryResult{}, err
	}
	attempts, err := uc.solves.RecentSolveTimes(ctx, u.ID, p, historyLength)
	if err != nil {
		return SolveHistoryResult{}, err
	}
	return SolveHistoryResult{
		Registered: true,
		Attempts:   attempts,
		Ao5:        average(attempts, 5),
		Ao12:       average(attempts, 12),
	}, nil
}

// average is solve.AverageOf, or nil when there is no average.
func average(attempts []solve.Attempt, n int) *solve.Mean {
	if m, ok := solve.AverageOf(attempts, n); ok {
		return new(m)
	}
	return nil
}
