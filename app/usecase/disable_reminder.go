package usecase

import "context"

// DisableReminder turns off a user's daily reminder, keeping its time and zone
// for the next /reminder show (/reminder disable).
//
// It is the one write that runs without a transaction and without
// EnsureUser. It is a single UPDATE, and a user with no row has no reminder to
// turn off, so creating the row would be wrong.
type DisableReminder struct {
	users     UserRepo
	reminders ReminderRepo
}

// NewDisableReminder returns the use case.
func NewDisableReminder(users UserRepo, reminders ReminderRepo) *DisableReminder {
	return &DisableReminder{users: users, reminders: reminders}
}

// Execute turns off the reminder of the user with this Discord ID. found is
// false when they have none, or no user row. A reminder that is already off
// is found, and stays off.
func (uc *DisableReminder) Execute(ctx context.Context, discordID int64) (found bool, err error) {
	u, ok, err := uc.users.GetUser(ctx, discordID)
	if err != nil || !ok {
		return false, err
	}
	return uc.reminders.DisableDailyReminder(ctx, u.ID)
}
