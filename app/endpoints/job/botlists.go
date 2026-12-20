package job

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"cubecrafter/app/platform/scheduler"
)

// statsJob posts the bot's server count, from the gateway, to one bot list,
// every hour.
func statsJob(name string, poster StatsPoster, gw Gateway, log *slog.Logger) scheduler.Job {
	return scheduler.Job{
		Name: name,
		Next: scheduler.Every(time.Hour),
		Run: func(ctx context.Context) error {
			n := gw.GuildCount()
			if err := poster.PostStats(ctx, n); err != nil {
				return fmt.Errorf("post server count to %s: %w", name, err)
			}
			log.Info("job: server count posted", "list", name, "servers", n)
			return nil
		},
	}
}
