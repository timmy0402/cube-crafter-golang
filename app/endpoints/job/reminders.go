package job

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"cubecrafter/app/adapter/discord"
	"cubecrafter/app/endpoints/embed"
	"cubecrafter/app/platform/scheduler"
	"cubecrafter/app/usecase"
)

// remindersJob sends the due daily reminders, at the start of every minute.
func remindersJob(uc Reminders, log *slog.Logger) scheduler.Job {
	badLogged := make(map[int64]bool) // only the job's goroutine uses it
	return scheduler.Job{
		Name: "reminders",
		Next: scheduler.Every(time.Minute),
		Run: func(ctx context.Context) error {
			res, err := uc.Execute(ctx)
			if err != nil {
				return fmt.Errorf("reminders: %w", err)
			}
			// A row that doesn't parse stays that way: say so once, not every
			// minute.
			for _, id := range res.BadIDs {
				if !badLogged[id] {
					badLogged[id] = true
					log.Warn("job: reminder skipped: its stored time or zone doesn't parse", "reminder", id)
				}
			}
			for _, err := range res.Failed {
				log.Warn("job: reminder failed", "err", err)
			}
			if res.Halted != nil {
				log.Warn("job: reminders stopped early, the rest wait for the next check", "err", res.Halted)
			}
			if res.Due > 0 {
				log.Info("job: reminders checked", "due", res.Due, "sent", res.Sent,
					"already_played", res.AlreadyPlayed, "unreachable", res.Unreachable,
					"deferred", res.Deferred, "failed", len(res.Failed))
			}
			return nil
		},
	}
}

// DMSender sends a direct message. *discord.Service satisfies it.
type DMSender interface {
	SendDM(ctx context.Context, userID int64, m discord.MessageRequest) error
}

// DMReminder is the usecase.Notifier that sends the daily reminder as a
// direct message.
type DMReminder struct {
	Sender DMSender
}

var _ usecase.Notifier = DMReminder{}

// RemindDaily sends the daily reminder to the user with this Discord ID.
func (d DMReminder) RemindDaily(ctx context.Context, discordID int64) error {
	return d.Sender.SendDM(ctx, discordID, discord.MessageRequest{Content: embed.DailyReminderDM})
}
