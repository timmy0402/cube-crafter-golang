package usecase

import (
	"context"

	"cubecrafter/app/domain/reminder"
)

// ShowReminder reads a user's daily reminder (/reminder show).
type ShowReminder struct {
	users     UserRepo
	reminders ReminderRepo
}

// NewShowReminder returns the use case.
func NewShowReminder(users UserRepo, reminders ReminderRepo) *ShowReminder {
	return &ShowReminder{users: users, reminders: reminders}
}

// Execute returns the reminder of the user with this Discord ID, whether it is
// on or off. ok is false when they have none, or no user row.
func (uc *ShowReminder) Execute(ctx context.Context, discordID int64) (r reminder.Reminder, ok bool, err error) {
	u, ok, err := uc.users.GetUser(ctx, discordID)
	if err != nil || !ok {
		return reminder.Reminder{}, false, err
	}
	return uc.reminders.GetDailyReminder(ctx, u.ID)
}
