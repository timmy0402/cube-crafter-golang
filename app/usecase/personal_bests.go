package usecase

import (
	"context"

	"cubecrafter/app/domain/puzzle"
	"cubecrafter/app/domain/solve"
)

// ShowPersonalBests reads a user's personal bests for one puzzle
// (/personal_bests).
type ShowPersonalBests struct {
	users UserRepo
	stats StatsRepo
}

// NewShowPersonalBests returns the use case.
func NewShowPersonalBests(users UserRepo, stats StatsRepo) *ShowPersonalBests {
	return &ShowPersonalBests{users: users, stats: stats}
}

// PersonalBestsResult is what /personal_bests shows.
type PersonalBestsResult struct {
	// Registered is false when the user has no row, so has never recorded a
	// solve. Bests is then empty.
	Registered bool
	// Bests are the stored bests. Every write that changes a solve recomputes
	// them from the whole history, so they aren't recomputed here.
	Bests solve.PersonalBests
}

// Execute reads the bests of the user with this Discord ID for puzzle p.
func (uc *ShowPersonalBests) Execute(ctx context.Context, discordID int64, p puzzle.Puzzle) (PersonalBestsResult, error) {
	u, ok, err := uc.users.GetUser(ctx, discordID)
	if err != nil || !ok {
		return PersonalBestsResult{}, err
	}
	bests, err := uc.stats.GetUserStat(ctx, u.ID, p)
	if err != nil {
		return PersonalBestsResult{}, err
	}
	return PersonalBestsResult{Registered: true, Bests: bests}, nil
}
