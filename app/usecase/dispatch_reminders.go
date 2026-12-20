package usecase

import (
	"context"
	"errors"
	"fmt"
	"time"

	"cubecrafter/app/domain/challenge"
	"cubecrafter/app/domain/civil"
	"cubecrafter/app/domain/reminder"
)

const (
	// reminderLimit bounds the work on one reminder: the read, the message
	// and the mark. Shutdown doesn't cut that work short, since a message sent
	// but not marked would go again after the restart, so this is also the
	// longest a check makes shutdown wait.
	reminderLimit = 15 * time.Second
	// reminderSendLimit bounds the message within reminderLimit, leaving time
	// for the mark after it.
	reminderSendLimit = 10 * time.Second
)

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
	Due int // reminders due at this check, up to where it stopped
	// Sent counts the reminders sent. AlreadyPlayed counts those not sent
	// because the user had already entered today's challenge, and
	// Unreachable those whose user can't be messaged. All three are marked
	// sent for the day.
	Sent, AlreadyPlayed, Unreachable int
	// Deferred counts due reminders left unmarked for a later check: today's
	// challenge isn't written yet, or Discord rate limited the message, so
	// nothing was sent.
	Deferred int
	// Failed holds a reminder's failed read, message or mark, each naming the
	// reminder. One whose read failed is neither sent nor marked, so the next
	// check tries it again. One whose message failed is still marked, and
	// waits for tomorrow. One whose mark failed after its message went out
	// stays unmarked, so the next check sends it again.
	Failed []error
	// Halted, when set, is why the check stopped before its last reminder:
	// Discord rate limited a message, or one ran out of time. The reminders
	// it didn't reach aren't marked or counted, so the next check takes them
	// up.
	Halted error
	// BadIDs are active reminders whose stored schedule no longer parses.
	BadIDs []int64
}

// Execute checks every active reminder once. A due one (reminder.IsDue) waits,
// unmarked, while today's challenge isn't written, since the message asks the
// user to play it. Otherwise it is sent, unless its user has already entered
// today's challenge: the UTC one (challenge.DateFor), not the one of their
// local date. Then it is marked sent for the user's local date, whatever came
// of the message, so it isn't tried again every minute; only a message Discord
// refused with a rate limit, which sent nothing, is left unmarked.
//
// A reminder once started is finished even if ctx ends, within reminderLimit;
// the ones not started yet wait for the next check. The check also stops when
// Discord rate limits a message or a message runs out of time, since the next
// ones would likely fare the same.
func (uc *DispatchReminders) Execute(ctx context.Context) (DispatchResult, error) {
	now := uc.clock.Now()
	active, badIDs, err := uc.reminders.ActiveDailyReminders(ctx)
	if err != nil {
		return DispatchResult{}, err
	}
	res := DispatchResult{BadIDs: badIDs}
	today := challenge.DateFor(now)
	var looked, written bool // whether today's challenge was looked up, and is written
	for _, r := range active {
		if ctx.Err() != nil {
			break
		}
		if !r.Schedule.IsDue(now, r.LastSent) {
			continue
		}
		res.Due++
		if !looked {
			if _, written, err = uc.challenges.GetDailyScramble(ctx, today); err != nil {
				return res, fmt.Errorf("today's challenge: %w", err)
			}
			looked = true
		}
		if !written {
			res.Deferred++
			continue
		}
		if uc.remind(ctx, r, now, today, &res) {
			break
		}
	}
	return res, nil
}

// remind handles one due reminder under its own context, which shutdown
// doesn't cancel, and records what happened in res. It reports whether the
// check should stop.
func (uc *DispatchReminders) remind(ctx context.Context, r reminder.Active, now time.Time, today civil.Date, res *DispatchResult) (halt bool) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), reminderLimit)
	defer cancel()
	fail := func(err error) {
		res.Failed = append(res.Failed, fmt.Errorf("reminder %d: %w", r.ID, err))
	}

	_, played, err := uc.challenges.GetDailySolve(ctx, r.UserID, today)
	if err != nil {
		fail(err)
		return false
	}

	var sendErr error
	if played {
		res.AlreadyPlayed++
	} else {
		sendCtx, cancelSend := context.WithTimeout(ctx, reminderSendLimit)
		sendErr = uc.notifier.RemindDaily(sendCtx, r.DiscordID)
		cancelSend()
		switch {
		case sendErr == nil:
			res.Sent++
		case errors.Is(sendErr, ErrRateLimited):
			// Nothing was sent, so it stays unmarked for a later check.
			res.Deferred++
			res.Halted = fmt.Errorf("reminder %d: %w", r.ID, sendErr)
			return true
		case errors.Is(sendErr, ErrRecipientUnreachable):
			res.Unreachable++
		default:
			fail(sendErr)
		}
	}

	if err := uc.reminders.MarkReminderSent(ctx, r.ID, r.Schedule.LocalDate(now)); err != nil {
		fail(fmt.Errorf("mark sent: %w", err))
	}
	if errors.Is(sendErr, context.DeadlineExceeded) {
		res.Halted = fmt.Errorf("reminder %d: %w", r.ID, sendErr)
		return true
	}
	return false
}
