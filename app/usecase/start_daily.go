package usecase

import (
	"context"
	"errors"

	"cubecrafter/app/domain/challenge"
)

// ErrNoDailyScramble means today's daily challenge has no scramble yet: the
// job that writes it hasn't run for today.
var ErrNoDailyScramble = errors.New("usecase: no daily scramble for today")

// StartDaily reads what /daily shows a user: today's challenge, or their entry
// if they already made one. It only reads, so a user with no row gets none.
type StartDaily struct {
	users      UserRepo
	challenges ChallengeRepo
	reminders  ReminderRepo
	clock      Clock
}

// NewStartDaily returns the use case.
func NewStartDaily(users UserRepo, challenges ChallengeRepo, reminders ReminderRepo, clock Clock) *StartDaily {
	return &StartDaily{users: users, challenges: challenges, reminders: reminders, clock: clock}
}

// StartDailyResult is what /daily shows.
type StartDailyResult struct {
	// Entered is true when the user already has an entry for today, which is
	// then Entry. Nothing else is set.
	Entered bool
	Entry   challenge.Entry
	// Daily is today's challenge, to attempt.
	Daily challenge.Daily
	// OfferReminder is true when the user has never set a daily reminder: no
	// user row, or no reminder, whether on or off.
	OfferReminder bool
}

// Execute reads today's challenge for the user with this Discord ID. Today is
// read once, so the challenge returned is the one its date says, even when the
// reads run past midnight UTC. With no scramble for today it returns
// ErrNoDailyScramble.
func (uc *StartDaily) Execute(ctx context.Context, discordID int64) (StartDailyResult, error) {
	day := challenge.DateFor(uc.clock.Now())
	u, hasUser, err := uc.users.GetUser(ctx, discordID)
	if err != nil {
		return StartDailyResult{}, err
	}
	if hasUser {
		e, entered, err := uc.challenges.GetDailySolve(ctx, u.ID, day)
		if err != nil {
			return StartDailyResult{}, err
		}
		if entered {
			return StartDailyResult{Entered: true, Entry: e}, nil
		}
	}
	d, ok, err := uc.challenges.GetDailyScramble(ctx, day)
	if err != nil {
		return StartDailyResult{}, err
	}
	if !ok {
		return StartDailyResult{}, ErrNoDailyScramble
	}
	offer := true
	if hasUser {
		_, hasReminder, err := uc.reminders.GetDailyReminder(ctx, u.ID)
		if err != nil {
			return StartDailyResult{}, err
		}
		offer = !hasReminder
	}
	return StartDailyResult{Daily: d, OfferReminder: offer}, nil
}
