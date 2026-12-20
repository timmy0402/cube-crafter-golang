package job

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"cubecrafter/app/platform/scheduler"
)

// dailyScrambleRetry is how soon a failed daily scramble is tried again, so a
// Scrambler outage at midnight delays the day's challenge instead of skipping
// it.
const dailyScrambleRetry = 5 * time.Minute

// dailyScrambleJob writes the day's challenge at 00:00 UTC, and at start, so a
// bot that was down at midnight fills the day in.
func dailyScrambleJob(uc DailyScramble, log *slog.Logger) scheduler.Job {
	return scheduler.Job{
		Name:  "daily-scramble",
		Next:  scheduler.DailyUTC(0, 0),
		Retry: dailyScrambleRetry,
		Run: func(ctx context.Context) error {
			res, err := uc.Execute(ctx)
			if err != nil {
				return fmt.Errorf("daily scramble for %s: %w", res.Date, err)
			}
			if res.Created {
				log.Info("job: daily scramble created", "date", res.Date.String())
			} else {
				log.Info("job: daily scramble already there", "date", res.Date.String())
			}
			return nil
		},
	}
}
