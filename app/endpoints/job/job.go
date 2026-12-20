// Package job holds the bot's scheduled jobs: what each one does, and when.
// The scheduler runs them; each logs what it did, and returns its failures
// for the scheduler to log.
package job

import (
	"context"
	"log/slog"

	"cubecrafter/app/adapter/discord/gateway"
	"cubecrafter/app/platform/scheduler"
	"cubecrafter/app/usecase"
)

// Deps is what the jobs need from the rest of the bot.
type Deps struct {
	DailyScramble DailyScramble
	Reminders     Reminders
	Gateway       Gateway
	// TopGG and BotList post the server count to each bot list. A nil one
	// isn't posted to: only production has them.
	TopGG, BotList StatsPoster
	// Pool reads the database pool's numbers, and Timers counts the timers,
	// for the runtime job's log line.
	Pool   func() PoolStats
	Timers Timers
	Log    *slog.Logger
}

// DailyScramble writes today's daily challenge. *usecase.GenerateDailyScramble
// satisfies it.
type DailyScramble interface {
	Execute(ctx context.Context) (usecase.GenerateDailyResult, error)
}

// Reminders sends the daily reminders that are due.
// *usecase.DispatchReminders satisfies it.
type Reminders interface {
	Execute(ctx context.Context) (usecase.DispatchResult, error)
}

// Gateway sets the bot's status and counts its servers. *gateway.Manager
// satisfies it.
type Gateway interface {
	UpdatePresence(ctx context.Context, p gateway.PresenceRequest) error
	GuildCount() int
}

// StatsPoster posts the bot's server count to a bot list. *topgg.Client and
// *botlist.Client satisfy it.
type StatsPoster interface {
	PostStats(ctx context.Context, guilds int) error
}

// All returns every job, the bot-list posts only for the lists with a
// poster.
func All(d Deps) []scheduler.Job {
	jobs := []scheduler.Job{
		dailyScrambleJob(d.DailyScramble, d.Log),
		remindersJob(d.Reminders, d.Log),
		presenceJob(d.Gateway),
		runtimeJob(d.Pool, d.Timers, d.Gateway, d.Log),
	}
	if d.TopGG != nil {
		jobs = append(jobs, statsJob("topgg", d.TopGG, d.Gateway, d.Log))
	}
	if d.BotList != nil {
		jobs = append(jobs, statsJob("botlist", d.BotList, d.Gateway, d.Log))
	}
	return jobs
}
