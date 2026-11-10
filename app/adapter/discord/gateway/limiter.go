package gateway

import (
	"context"
	"slices"
	"sync"
	"time"
)

// Gateway send limits.
const (
	sendLimit         = 120 // sends per connection per window
	sendWindow        = 60 * time.Second
	heartbeatReserved = 5 // slots only heartbeats may use
	identifyInterval  = 5 * time.Second
)

// sendLimiter keeps one connection under Discord's 120 sends per 60 s.
// The last few slots are kept for heartbeats, so a burst of other sends can
// never delay a heartbeat into a zombie disconnect.
type sendLimiter struct {
	limit    int
	reserved int
	window   time.Duration

	mu   sync.Mutex
	sent []time.Time // send times inside the window, oldest first
}

func newSendLimiter(limit, reserved int, window time.Duration) *sendLimiter {
	return &sendLimiter{limit: limit, reserved: reserved, window: window}
}

// wait blocks until a send is allowed and records it.
func (l *sendLimiter) wait(ctx context.Context, heartbeat bool) error {
	capacity := l.limit
	if !heartbeat {
		capacity -= l.reserved
	}
	for {
		l.mu.Lock()
		now := time.Now()
		if i := slices.IndexFunc(l.sent, func(t time.Time) bool { return now.Sub(t) < l.window }); i < 0 {
			l.sent = l.sent[:0]
		} else {
			l.sent = slices.Delete(l.sent, 0, i)
		}
		if len(l.sent) < capacity {
			l.sent = append(l.sent, now)
			l.mu.Unlock()
			return nil
		}
		// The send that must leave the window before this one fits.
		delay := l.window - now.Sub(l.sent[len(l.sent)-capacity])
		l.mu.Unlock()
		if err := sleep(ctx, delay); err != nil {
			return err
		}
	}
}

// identifyLimiter allows one Identify per interval for each rate-limit key,
// shard_id % max_concurrency. It is shared by every shard in the process.
type identifyLimiter struct {
	maxConcurrency int
	interval       time.Duration

	mu   sync.Mutex
	next map[int]time.Time // earliest time the key may identify again
}

func newIdentifyLimiter(maxConcurrency int, interval time.Duration) *identifyLimiter {
	return &identifyLimiter{
		maxConcurrency: max(maxConcurrency, 1),
		interval:       interval,
		next:           make(map[int]time.Time),
	}
}

// wait reserves the shard's next identify slot and sleeps until it arrives.
func (l *identifyLimiter) wait(ctx context.Context, shardID int) error {
	key := shardID % l.maxConcurrency

	l.mu.Lock()
	at := time.Now()
	if next := l.next[key]; next.After(at) {
		at = next
	}
	l.next[key] = at.Add(l.interval)
	l.mu.Unlock()

	return sleep(ctx, time.Until(at))
}

// sleep waits for d or until ctx is done, returning ctx's error in that case.
func sleep(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		return ctx.Err()
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}
