package job

import (
	"context"
	"time"

	"cubecrafter/app/adapter/discord/gateway"
	"cubecrafter/app/endpoints/embed"
	"cubecrafter/app/platform/scheduler"
)

// presenceJob moves the bot's status to the next of embed.Statuses every 15
// minutes, starting with the first.
func presenceJob(gw Gateway) scheduler.Job {
	next := 0 // only the job's goroutine uses it
	return scheduler.Job{
		Name: "presence",
		Next: scheduler.Every(15 * time.Minute),
		Run: func(ctx context.Context) error {
			statuses := embed.Statuses(gw.GuildCount())
			activity := statuses[next%len(statuses)]
			next++
			return gw.UpdatePresence(ctx, gateway.PresenceRequest{
				Status:     gateway.StatusOnline,
				Activities: []gateway.ActivityRequest{activity},
			})
		},
	}
}
