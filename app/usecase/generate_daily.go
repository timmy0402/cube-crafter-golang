package usecase

import (
	"context"

	"cubecrafter/app/domain/challenge"
	"cubecrafter/app/domain/civil"
)

// GenerateDailyScramble writes today's daily challenge, if it isn't written
// yet. Running it again the same day changes nothing.
type GenerateDailyScramble struct {
	challenges ChallengeRepo
	scrambles  ScrambleSource
	clock      Clock
}

// NewGenerateDailyScramble returns the use case.
func NewGenerateDailyScramble(challenges ChallengeRepo, scrambles ScrambleSource, clock Clock) *GenerateDailyScramble {
	return &GenerateDailyScramble{challenges: challenges, scrambles: scrambles, clock: clock}
}

// GenerateDailyResult says what GenerateDailyScramble did.
type GenerateDailyResult struct {
	Date civil.Date // today's challenge date (UTC)
	// Created is true when this call wrote the challenge, false when it was
	// already there.
	Created bool
}

// Execute writes today's challenge: a scramble of challenge.Puzzle with its
// picture. When today's is already stored it returns at once, without asking
// the Scrambler. A Scrambler failure is returned (it wraps
// ErrScramblerUnavailable) with nothing written.
func (uc *GenerateDailyScramble) Execute(ctx context.Context) (GenerateDailyResult, error) {
	res := GenerateDailyResult{Date: challenge.DateFor(uc.clock.Now())}
	if _, ok, err := uc.challenges.GetDailyScramble(ctx, res.Date); err != nil || ok {
		return res, err
	}
	sc, err := uc.scrambles.One(ctx, challenge.Puzzle)
	if err != nil {
		return res, err
	}
	// Another writer may have stored it meanwhile: then nothing is inserted.
	res.Created, err = uc.challenges.InsertDailyScramble(ctx, challenge.Daily{
		Date:     res.Date,
		Puzzle:   challenge.Puzzle,
		Scramble: sc.Text,
		Image:    sc.Image,
	})
	return res, err
}
