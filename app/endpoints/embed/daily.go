package embed

import "cubecrafter/app/domain/solve"

// Replies of /daily. Every one is seen only by the user who used it.
const (
	// DailyNotGenerated answers /daily when today's scramble hasn't been
	// written yet.
	DailyNotGenerated = "Daily scramble not generated yet. Come back later."
	// DailyReminderOffer is the line above the "Remind me daily" button, sent
	// under a /daily to a user who has never set a reminder.
	DailyReminderOffer = "Want a daily reminder? Click below to set a time and timezone."
)

// DailyAlreadyDone answers /daily for a user who already entered today's
// challenge, with the time of their entry as /time shows it.
func DailyAlreadyDone(a solve.Attempt) string {
	return "You already did your daily, your time is " + attemptTime(a) + ". Come back tomorrow please ☺️"
}
