package gateway

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestSendLimiter(t *testing.T) {
	const window = 150 * time.Millisecond
	l := newSendLimiter(3, 1, window)
	ctx := t.Context()

	start := time.Now()
	for range 2 {
		if err := l.wait(ctx, false); err != nil {
			t.Fatal(err)
		}
	}
	// The reserved slot is still free for a heartbeat.
	if err := l.wait(ctx, true); err != nil {
		t.Fatal(err)
	}
	if d := time.Since(start); d > window/2 {
		t.Fatalf("sends inside the limit took %v", d)
	}

	// The window is full: a normal send waits for the oldest to expire.
	short, cancel := context.WithTimeout(ctx, 10*time.Millisecond)
	defer cancel()
	if err := l.wait(short, false); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("wait on a full window = %v, want DeadlineExceeded", err)
	}
	if err := l.wait(ctx, false); err != nil {
		t.Fatal(err)
	}
	if d := time.Since(start); d < window*8/10 {
		t.Fatalf("send over the limit went through after %v, want about %v", d, window)
	}
}

func TestIdentifyLimiterSpacesEachKey(t *testing.T) {
	const interval = 100 * time.Millisecond
	l := newIdentifyLimiter(2, interval)
	ctx := t.Context()

	start := time.Now()
	for _, shard := range []int{0, 1} { // keys 0 and 1: both start at once
		if err := l.wait(ctx, shard); err != nil {
			t.Fatal(err)
		}
	}
	if d := time.Since(start); d > interval/2 {
		t.Fatalf("first identify per key waited %v", d)
	}
	if err := l.wait(ctx, 2); err != nil { // key 0 again
		t.Fatal(err)
	}
	if d := time.Since(start); d < interval*8/10 {
		t.Fatalf("second identify on key 0 came after %v, want about %v", d, interval)
	}
}

func TestSleep(t *testing.T) {
	if err := sleep(t.Context(), 0); err != nil {
		t.Fatalf("sleep(0) = %v, want nil", err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := sleep(ctx, time.Hour); !errors.Is(err, context.Canceled) {
		t.Fatalf("sleep on a cancelled context = %v, want Canceled", err)
	}
}

func TestIdentifyBudgetTake(t *testing.T) {
	tests := []struct {
		name          string
		remaining     int
		resetAt       time.Duration // from now
		wantOK        bool
		wantRemaining int
	}{
		{"spends one", 5, time.Hour, true, 4},
		{"none left", 0, time.Hour, false, 0},
		{"refills after the reset", 0, -time.Second, true, 999},
	}
	for _, tt := range tests {
		b := identifyBudget{total: 1000, remaining: tt.remaining, resetAt: time.Now().Add(tt.resetAt)}

		if ok := b.take(); ok != tt.wantOK || b.remaining != tt.wantRemaining {
			t.Errorf("%s: take = %v with %d left, want %v with %d left",
				tt.name, ok, b.remaining, tt.wantOK, tt.wantRemaining)
		}
	}
}
