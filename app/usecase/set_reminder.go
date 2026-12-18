package usecase

import (
	"context"

	"cubecrafter/app/domain/reminder"
)

// SetReminder sets a user's daily reminder, or changes it (/reminder set and
// its forms).
type SetReminder struct {
	tx TxManager
}

// NewSetReminder returns the use case.
func NewSetReminder(tx TxManager) *SetReminder {
	return &SetReminder{tx: tx}
}

// SetReminderInput is the user and what they entered: a time, HH:MM on a
// 24-hour clock, and an IANA time zone.
type SetReminderInput struct {
	DiscordID int64
	Username  string
	Time      string
	Timezone  string
}

// Execute stores the reminder, turned on and not yet sent, and returns its
// schedule. A time or zone that doesn't parse returns reminder.ErrInvalidTime
// or reminder.ErrInvalidTimezone before the transaction, so nothing is
// written, not even the user row.
func (uc *SetReminder) Execute(ctx context.Context, in SetReminderInput) (reminder.Schedule, error) {
	s, err := reminder.ParseSchedule(in.Time, in.Timezone)
	if err != nil {
		return reminder.Schedule{}, err
	}
	err = uc.tx.WithTx(ctx, func(tx Store) error {
		// First, to lock the user's row: see UserRepo.
		u, err := tx.EnsureUser(ctx, in.DiscordID, in.Username)
		if err != nil {
			return err
		}
		return tx.UpsertDailyReminder(ctx, u.ID, s)
	})
	if err != nil {
		return reminder.Schedule{}, err
	}
	return s, nil
}
