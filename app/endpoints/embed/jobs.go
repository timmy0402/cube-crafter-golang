package embed

import (
	"fmt"

	"cubecrafter/app/adapter/discord/gateway"
)

// DailyReminderDM is the direct message a daily reminder sends.
const DailyReminderDM = "⏰ Time for your daily Rubik's scramble! " +
	"Run `/daily` in any server with the bot. \n Please give us a vote or review on https://top.gg/bot/1197268536918278236"

// Statuses are the activities the bot's status cycles through, for a bot in
// this many servers. Discord writes the verb itself ("Watching", "Competing
// in"), so a name never repeats it.
func Statuses(servers int) []gateway.ActivityRequest {
	return []gateway.ActivityRequest{
		{Type: gateway.ActivityWatching, Name: fmt.Sprintf("/scramble for %d servers", servers)},
		{Type: gateway.ActivityCompeting, Name: "/daily"},
		{Type: gateway.ActivityWatching, Name: "Begging for review on https://top.gg/bot/1197268536918278236"},
	}
}
