// Package scheduler runs the bot's background jobs: each one once at start,
// then again whenever its schedule says, until the context ends. It knows
// nothing about what a job does.
package scheduler

import (
	"context"
	"fmt"
	"log/slog"
	"runtime/debug"
	"sync"
	"time"
)

// Job is one background job.
type Job struct {
	Name string
	// Next returns when the job runs again after a run that ended at now.
	Next func(now time.Time) time.Time
	// Retry is how soon a failed run is tried again, but never later than
	// Next would run it. Zero waits for Next.
	Retry time.Duration
	// Run does the job's work. Its context ends at shutdown. An error is
	// logged by the Runner, so Run doesn't log its own failures.
	Run func(ctx context.Context) error
}

// Every runs a job at each multiple of d on the clock: Every(time.Minute) at
// the start of each minute, Every(time.Hour) on the hour (UTC).
func Every(d time.Duration) func(time.Time) time.Time {
	return func(now time.Time) time.Time {
		return now.Truncate(d).Add(d)
	}
}

// DailyUTC runs a job once a day, at hour:minute UTC.
func DailyUTC(hour, minute int) func(time.Time) time.Time {
	return func(now time.Time) time.Time {
		now = now.UTC()
		next := time.Date(now.Year(), now.Month(), now.Day(), hour, minute, 0, 0, time.UTC)
		if !next.After(now) {
			next = next.AddDate(0, 0, 1)
		}
		return next
	}
}

// Runner runs jobs, each on its own goroutine, and waits for them to stop.
// Call Start and StartWhen before Wait.
type Runner struct {
	log *slog.Logger
	wg  sync.WaitGroup
}

// NewRunner returns a Runner that logs to log.
func NewRunner(log *slog.Logger) *Runner {
	return &Runner{log: log}
}

// Start runs each job at once, then whenever its Next says, until ctx ends.
// Runs of one job never overlap: the next is scheduled when one ends.
func (r *Runner) Start(ctx context.Context, jobs ...Job) {
	for _, j := range jobs {
		r.wg.Go(func() { r.loop(ctx, j) })
	}
}

// StartWhen starts the jobs once ready is closed, or never if ctx ends
// first. Wait waits for this too.
func (r *Runner) StartWhen(ctx context.Context, ready <-chan struct{}, jobs ...Job) {
	r.wg.Go(func() {
		select {
		case <-ready:
			r.Start(ctx, jobs...)
		case <-ctx.Done():
		}
	})
}

// Wait blocks until every job has stopped, which happens once the context
// given to Start ends and each job's run in progress returns.
func (r *Runner) Wait() {
	r.wg.Wait()
}

func (r *Runner) loop(ctx context.Context, j Job) {
	log := r.log.With("job", j.Name)
	for ctx.Err() == nil {
		err := run(ctx, j)
		now := time.Now()
		next := j.Next(now)
		if err != nil {
			if ctx.Err() != nil {
				return // cut short by shutdown
			}
			if j.Retry > 0 {
				next = earliest(next, now.Add(j.Retry))
			}
			log.Warn("scheduler: job failed", "err", err, "next", next.UTC().Format(time.DateTime))
		}
		timer := time.NewTimer(next.Sub(now))
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
	}
}

// run calls j.Run, turning a panic into an error that carries the stack.
func run(ctx context.Context, j Job) (err error) {
	defer func() {
		if p := recover(); p != nil {
			err = fmt.Errorf("panic: %v\n%s", p, debug.Stack())
		}
	}()
	return j.Run(ctx)
}

func earliest(a, b time.Time) time.Time {
	if b.Before(a) {
		return b
	}
	return a
}
