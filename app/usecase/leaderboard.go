package usecase

import (
	"context"

	"cubecrafter/app/domain/challenge"
)

// Leaderboard ranks one server's entries in today's daily challenge
// (/leaderboard).
type Leaderboard struct {
	members    MemberSource
	challenges ChallengeRepo
	clock      Clock
}

// NewLeaderboard returns the use case.
func NewLeaderboard(members MemberSource, challenges ChallengeRepo, clock Clock) *Leaderboard {
	return &Leaderboard{members: members, challenges: challenges, clock: clock}
}

// LeaderboardResult is what /leaderboard shows.
type LeaderboardResult struct {
	GuildName string
	// Standings are today's entries of the server's members, in leaderboard
	// order (challenge.Rank). Empty when none of them has entered.
	Standings []challenge.Standing
}

// Execute reads the leaderboard of the server with this ID for the challenge
// that is current now. Today is read before the member list is fetched, so a
// fetch that runs past midnight UTC still shows the day the command was used.
func (uc *Leaderboard) Execute(ctx context.Context, guildID int64) (LeaderboardResult, error) {
	day := challenge.DateFor(uc.clock.Now())
	g, err := uc.members.GuildMembers(ctx, guildID)
	if err != nil {
		return LeaderboardResult{}, err
	}
	standings, err := uc.challenges.Leaderboard(ctx, day, g.MemberIDs)
	if err != nil {
		return LeaderboardResult{}, err
	}
	challenge.Rank(standings)
	return LeaderboardResult{GuildName: g.Name, Standings: standings}, nil
}
