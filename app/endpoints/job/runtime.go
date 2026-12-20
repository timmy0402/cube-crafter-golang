package job

import (
	"context"
	"log/slog"
	"math"
	"runtime"
	"time"

	"cubecrafter/app/platform/scheduler"
)

// PoolStats is a reading of the database connection pool.
type PoolStats struct {
	Total, Acquired, Idle, Max int32
	// Waits counts the requests for a connection that found none idle and
	// had to wait, and WaitTime is how long they waited in all, both since
	// the pool opened.
	Waits    int64
	WaitTime time.Duration
}

// Timers counts the timers held in memory. *session.Store satisfies it.
type Timers interface {
	Len() int
}

// runtimeJob logs what the bot holds every 15 minutes: goroutines, memory,
// database connections, timers and servers. Over days, a leak shows as a
// number that keeps climbing instead of returning to where it was, and a
// growing Waits as a pool too small for its load.
func runtimeJob(pool func() PoolStats, timers Timers, gw Gateway, log *slog.Logger) scheduler.Job {
	return scheduler.Job{
		Name: "runtime",
		Next: scheduler.Every(15 * time.Minute),
		Run: func(context.Context) error {
			var mem runtime.MemStats
			runtime.ReadMemStats(&mem)
			p := pool()
			log.Info("job: runtime",
				"goroutines", runtime.NumGoroutine(),
				"heap_mb", megabytes(mem.HeapAlloc),
				"sys_mb", megabytes(mem.Sys),
				"pool_total", p.Total,
				"pool_acquired", p.Acquired,
				"pool_idle", p.Idle,
				"pool_max", p.Max,
				"pool_waits", p.Waits,
				"pool_wait", p.WaitTime.Round(time.Millisecond),
				"timers", timers.Len(),
				"guilds", gw.GuildCount())
			return nil
		},
	}
}

// megabytes converts a byte count to MiB, to one decimal place.
func megabytes(b uint64) float64 {
	return math.Round(float64(b)/(1<<20)*10) / 10
}
