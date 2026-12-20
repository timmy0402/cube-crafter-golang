package usecase

import (
	"context"
	"errors"
	"fmt"
	"time"

	"cubecrafter/app/domain/challenge"
)

// reminderSendLimit bounds one reminder's message. Shutdown doesn't cut a
// message short, since its reminder is already marked sent, so this is also
// the longest a check makes shutdown wait.
const reminderSendLimit = 10 * time.Second

// DispatchReminders sends the daily reminders that are due. It runs every
// minute.
type DispatchReminders struct {
	reminders  ReminderRepo
	challenges ChallengeRepo
	notifier   Notifier
	clock      Clock
}

// NewDispatchReminders returns the use case.
func NewDispatchReminders(reminders ReminderRepo, challenges ChallengeRepo, notifier Notifier, clock Clock) *DispatchReminders {
	return &DispatchReminders{reminders: reminders, challenges: challenges, notifier: notifier, clock: clock}
}

// DispatchResult says what one check did.
type DispatchResult struct {
	Due int // reminders due at this check
	// Sent counts the reminders sent. AlreadyPlayed counts those not sent
	// because the user had already entered today's challenge, and
	// Unreachable those whose user can't be messaged. All three are marked
	// sent for the day.
	Sent, AlreadyPlayed, Unreachable int
	// Failed holds a reminder's failed read, mark or message, each naming the
	// reminder. One whose read or mark failed isn't marked, so the next check
	// tries it again; one whose message failed is marked, and waits for
	// tomorrow.
	Failed []error
	// BadIDs are active reminders whose stored schedule no longer parses.
	BadIDs []int64
}

// Execute checks every active reminder once. A due one (reminder.IsDue) is
// sent unless its user has already entered today's challenge, which is the
// UTC one (challenge.DateFor) that the reminder asks them to play, not the
// one of their local date. Either way it is marked sent for the user's local
// date before anything is sent, so a failed mark sends nothing and can never
// lead to a second message. Once ctx ends, the reminders not yet reached wait
// for the next check.
func (uc *DispatchReminders) Execute(ctx context.Context) (DispatchResult, error) {
	now := uc.clock.Now()
	active, badIDs, err := uc.reminders.ActiveDailyReminders(ctx)
	if err != nil {
		return DispatchResult{}, err
	}
	res := DispatchResult{BadIDs: badIDs}
	today := challenge.DateFor(now)
	for _, r := range active {
		if ctx.Err() != nil {
			break
		}
		if !r.Schedule.IsDue(now, r.LastSent) {
			continue
		}
		res.Due++
		_, played, err := uc.challenges.GetDailySolve(ctx, r.UserID, today)
		if err == nil {
			err = uc.reminders.MarkReminderSent(ctx, r.ID, r.Schedule.LocalDate(now))
		}
		if err != nil {
			if ctx.Err() != nil {
				break
			}
			res.Failed = append(res.Failed, fmt.Errorf("reminder %d: %w", r.ID, err))
			continue
		}
		if played {
			res.AlreadyPlayed++
			continue
		}
		switch err := uc.send(ctx, r.DiscordID); {
		case err == nil:
			res.Sent++
		case errors.Is(err, ErrRecipientUnreachable):
			res.Unreachable++
		default:
			res.Failed = append(res.Failed, fmt.Errorf("reminder %d: %w", r.ID, err))
		}
	}
	return res, nil
}

// send sends one reminder, without letting shutdown cut it short.
func (uc *DispatchReminders) send(ctx context.Context, discordID int64) error {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), reminderSendLimit)
	defer cancel()
	return uc.notifier.RemindDaily(ctx, discordID)
}
