package embed

import (
	"fmt"

	"cubecrafter/app/domain/reminder"
)

// Replies of /reminder and its forms. Only the user who used them sees them.
const (
	// PickTimezone heads the time zone menu that starts setting a reminder.
	PickTimezone = "Pick your timezone:"
	// InvalidReminderTime refuses a time that isn't HH:MM on a 24-hour clock.
	InvalidReminderTime = "Invalid time. Use 24-hour `HH:MM` (e.g. `09:00`)."
	// ReminderSaveFailed answers a form whose reminder couldn't be stored.
	ReminderSaveFailed = "Couldn't save your reminder. Please try again later."
	// NoReminder answers /reminder show for a user with no reminder.
	NoReminder = "No reminder set. Use `/reminder set` to create one."
	// ReminderFetchFailed answers /reminder show when the reminder couldn't be
	// read.
	ReminderFetchFailed = "Couldn't fetch your reminder. Please try again later."
	// NoReminderToDisable answers /reminder disable for a user with no
	// reminder.
	NoReminderToDisable = "You don't have a reminder set yet. Use `/reminder set` to create one."
	// ReminderDisabled confirms /reminder disable.
	ReminderDisabled = "Your daily reminder is now off. Use `/reminder set` to turn it back on."
	// ReminderDisableFailed answers /reminder disable when the reminder
	// couldn't be turned off.
	ReminderDisableFailed = "Couldn't disable your reminder. Please try again later."
)

// UnknownTimezone refuses a time zone the zone database doesn't have, shown as
// the user typed it.
func UnknownTimezone(tz string) string {
	return fmt.Sprintf("Unknown IANA timezone `%s`. Try `America/New_York`, `Europe/London`, `Asia/Tokyo`, etc.", tz)
}

// ReminderSet confirms a reminder set to schedule s.
func ReminderSet(s reminder.Schedule) string {
	return fmt.Sprintf("Reminder set for **%s** in **%s**. I'll DM you each day — make sure your DMs are open.", s.Time(), s.Timezone())
}

// ReminderSettings answers /reminder show: the reminder's time and zone, and
// whether it is on.
func ReminderSettings(r reminder.Reminder) string {
	status := "Off"
	if r.Active {
		status = "On"
	}
	return fmt.Sprintf("**Daily reminder**\nTime: `%s`\nTimezone: `%s`\nStatus: **%s**", r.Schedule.Time(), r.Schedule.Timezone(), status)
}
