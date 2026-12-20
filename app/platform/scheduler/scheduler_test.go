package scheduler

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"sync"
	"testing"
	"testing/synctest"
	"time"
)

func TestEvery(t *testing.T) {
	at := func(h, m, s int) time.Time { return time.Date(2026, 12, 19, h, m, s, 0, time.UTC) }
	tests := []struct {
		d    time.Duration
		now  time.Time
		want time.Time
	}{
		{time.Minute, at(9, 0, 0), at(9, 1, 0)}, // on the boundary: the next one
		{time.Minute, at(9, 0, 59), at(9, 1, 0)},
		{15 * time.Minute, at(9, 7, 30), at(9, 15, 0)},
		{time.Hour, at(23, 30, 0), at(0, 0, 0).AddDate(0, 0, 1)},
	}
	for _, tt := range tests {
		if got := Every(tt.d)(tt.now); !got.Equal(tt.want) {
			t.Errorf("Every(%v)(%v) = %v, want %v", tt.d, tt.now, got, tt.want)
		}
	}
}

func TestDailyUTC(t *testing.T) {
	chicago, err := time.LoadLocation("America/Chicago")
	if err != nil {
		t.Fatal(err)
	}
	midnight := time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC)
	tests := []struct {
		name string
		now  time.Time
		want time.Time
	}{
		{"during the day", time.Date(2026, 12, 19, 15, 0, 0, 0, time.UTC), midnight},
		{"at midnight: the next one", time.Date(2026, 12, 19, 0, 0, 0, 0, time.UTC), midnight},
		{"just before midnight", time.Date(2026, 12, 19, 23, 59, 59, 0, time.UTC), midnight},
		// 18:00 in Chicago is already midnight UTC: the next run is a day later.
		{"another zone", time.Date(2026, 12, 19, 18, 0, 0, 0, chicago), midnight.AddDate(0, 0, 1)},
	}
	for _, tt := range tests {
		if got := DailyUTC(0, 0)(tt.now); !got.Equal(tt.want) {
			t.Errorf("%s: DailyUTC(0, 0)(%v) = %v, want %v", tt.name, tt.now, got, tt.want)
		}
	}
}

// recorder records when a job's runs start, as time since the bubble began.
type recorder struct {
	begin time.Time

	mu      sync.Mutex
	starts  []time.Duration
	running int
	maxRun  int // the most runs at once
}

func newRecorder() *recorder { return &recorder{begin: time.Now()} }

// run records a run, which takes d (in fake time) and returns err.
func (r *recorder) run(ctx context.Context, d time.Duration, err error) error {
	r.mu.Lock()
	r.starts = append(r.starts, time.Since(r.begin))
	r.running++
	r.maxRun = max(r.maxRun, r.running)
	r.mu.Unlock()
	defer func() {
		r.mu.Lock()
		r.running--
		r.mu.Unlock()
	}()
	if d > 0 {
		select {
		case <-time.After(d):
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	return err
}

func (r *recorder) got() []time.Duration {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.starts)
}

func newTestRunner() *Runner { return NewRunner(slog.New(slog.DiscardHandler)) }

func TestRunnerRunsAtStartThenOnSchedule(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		time.Sleep(20 * time.Second) // start mid-minute
		rec := newRecorder()
		ctx, cancel := context.WithCancel(t.Context())
		r := newTestRunner()
		r.Start(ctx, Job{Name: "tick", Next: Every(time.Minute), Run: func(ctx context.Context) error { return rec.run(ctx, 0, nil) }})

		time.Sleep(2*time.Minute + 10*time.Second)
		synctest.Wait()
		cancel()
		r.Wait()

		want := []time.Duration{0, 40 * time.Second, 100 * time.Second} // at start, then on each minute
		if got := rec.got(); !slices.Equal(got, want) {
			t.Fatalf("runs at %v, want %v", got, want)
		}
	})
}

func TestRunnerRetriesFailureNoLaterThanNext(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		// The bubble starts at midnight UTC. Fail the first two runs, then
		// succeed: retries every 5 min, then the next day's run.
		rec := newRecorder()
		var calls int
		ctx, cancel := context.WithCancel(t.Context())
		r := newTestRunner()
		r.Start(ctx, Job{Name: "daily", Next: DailyUTC(0, 0), Retry: 5 * time.Minute, Run: func(ctx context.Context) error {
			calls++
			if calls <= 2 {
				return rec.run(ctx, 0, errors.New("down"))
			}
			return rec.run(ctx, 0, nil)
		}})
		time.Sleep(24*time.Hour + time.Minute)
		synctest.Wait()
		cancel()
		r.Wait()

		want := []time.Duration{0, 5 * time.Minute, 10 * time.Minute, 24 * time.Hour}
		if got := rec.got(); !slices.Equal(got, want) {
			t.Fatalf("runs at %v, want %v", got, want)
		}
	})
}

func TestRunnerRetryIsCappedByNext(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		time.Sleep(24*time.Hour - 2*time.Minute) // 23:58 UTC
		rec := newRecorder()
		var calls int
		ctx, cancel := context.WithCancel(t.Context())
		r := newTestRunner()
		r.Start(ctx, Job{Name: "daily", Next: DailyUTC(0, 0), Retry: 5 * time.Minute, Run: func(ctx context.Context) error {
			calls++
			if calls == 1 {
				return rec.run(ctx, 0, errors.New("down"))
			}
			return rec.run(ctx, 0, nil)
		}})
		time.Sleep(10 * time.Minute)
		synctest.Wait()
		cancel()
		r.Wait()

		// The retry would be at 00:03; midnight comes first.
		want := []time.Duration{0, 2 * time.Minute}
		if got := rec.got(); !slices.Equal(got, want) {
			t.Fatalf("runs at %v, want %v", got, want)
		}
	})
}

func TestRunnerNeverOverlapsRuns(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		rec := newRecorder()
		ctx, cancel := context.WithCancel(t.Context())
		r := newTestRunner()
		// Each run takes 90 s, longer than the minute between runs.
		r.Start(ctx, Job{Name: "slow", Next: Every(time.Minute), Run: func(ctx context.Context) error { return rec.run(ctx, 90*time.Second, nil) }})
		time.Sleep(5 * time.Minute)
		synctest.Wait()
		cancel()
		r.Wait()

		// Each run is scheduled from when the one before it ended: 0, ends at
		// 1:30, next at 2:00, ends at 3:30, next at 4:00.
		want := []time.Duration{0, 2 * time.Minute, 4 * time.Minute}
		if got := rec.got(); !slices.Equal(got, want) {
			t.Fatalf("runs at %v, want %v", got, want)
		}
		if rec.maxRun != 1 {
			t.Fatalf("%d runs at once, want 1", rec.maxRun)
		}
	})
}

func TestRunnerStopsOnCancel(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		r := newTestRunner()
		var cut bool
		r.Start(ctx, Job{Name: "long", Next: Every(time.Hour), Run: func(ctx context.Context) error {
			<-ctx.Done() // a run in progress sees the shutdown
			cut = true
			return ctx.Err()
		}})
		synctest.Wait()
		cancel()
		r.Wait() // returns: the run ended, and no other is scheduled
		if !cut {
			t.Fatal("the run in progress didn't see its context end")
		}
	})
}

func TestRunnerRecoversPanic(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		rec := newRecorder()
		var calls int
		ctx, cancel := context.WithCancel(t.Context())
		r := newTestRunner()
		r.Start(ctx, Job{Name: "panicky", Next: Every(time.Minute), Retry: 10 * time.Second, Run: func(ctx context.Context) error {
			calls++
			_ = rec.run(ctx, 0, nil)
			if calls == 1 {
				panic("boom")
			}
			return nil
		}})
		time.Sleep(30 * time.Second)
		synctest.Wait()
		cancel()
		r.Wait()

		// A panic is a failure: retried after 10 s, and the job goes on.
		want := []time.Duration{0, 10 * time.Second}
		if got := rec.got(); !slices.Equal(got, want) {
			t.Fatalf("runs at %v, want %v", got, want)
		}
	})
}

func TestRunnerStartWhen(t *testing.T) {
	t.Run("starts once ready", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			rec := newRecorder()
			ready := make(chan struct{})
			ctx, cancel := context.WithCancel(t.Context())
			r := newTestRunner()
			r.StartWhen(ctx, ready, Job{Name: "tick", Next: Every(time.Hour), Run: func(ctx context.Context) error { return rec.run(ctx, 0, nil) }})

			time.Sleep(time.Minute)
			synctest.Wait()
			if got := rec.got(); len(got) != 0 {
				t.Fatalf("ran at %v before ready", got)
			}
			close(ready)
			synctest.Wait()
			cancel()
			r.Wait()
			if got := rec.got(); !slices.Equal(got, []time.Duration{time.Minute}) {
				t.Fatalf("runs at %v, want one at ready (1m)", got)
			}
		})
	})
	t.Run("never starts if cancelled first", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			r := newTestRunner()
			r.StartWhen(ctx, make(chan struct{}), Job{Name: "tick", Next: Every(time.Hour), Run: func(context.Context) error {
				t.Error("ran without ready")
				return nil
			}})
			cancel()
			r.Wait()
		})
	})
}
