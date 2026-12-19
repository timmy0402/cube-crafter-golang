package catalog

import (
	"context"
	"errors"
	"slices"
	"sync"
	"testing"
	"testing/synctest"
	"time"
)

// fakeSource answers every key with its own name as the data, except those in
// fail. If delay is set, each call takes that long, or until ctx ends. It
// records how many calls ran at once.
type fakeSource struct {
	fail  map[string]bool
	delay time.Duration

	mu         sync.Mutex
	running    int
	maxRunning int
	calls      int
	failErr    error
}

func (f *fakeSource) GetObject(ctx context.Context, key string) ([]byte, error) {
	f.mu.Lock()
	f.calls++
	f.running++
	f.maxRunning = max(f.maxRunning, f.running)
	f.mu.Unlock()
	defer func() {
		f.mu.Lock()
		f.running--
		f.mu.Unlock()
	}()
	if f.delay > 0 {
		select {
		case <-time.After(f.delay):
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	if f.fail[key] {
		return nil, f.failErr
	}
	return []byte(key), nil
}

func TestPreload(t *testing.T) {
	failErr := errors.New("403 AccessDenied")
	src := &fakeSource{fail: map[string]bool{"oll/13.png": true, "pll/Aa.png": true}, failErr: failErr}

	im, r := Preload(t.Context(), src)

	if src.calls != 78 {
		t.Errorf("%d fetches, want one for each of the 78 cases", src.calls)
	}
	if r.Loaded != 76 || im.Len() != 76 {
		t.Errorf("loaded %d (Images has %d), want 76", r.Loaded, im.Len())
	}
	// In set order (OLL first), then group order: Knight Move Shape is OLL's,
	// Adjacent Corner Swap PLL's.
	if want := []string{"oll/13.png", "pll/Aa.png"}; !slices.Equal(r.Missing, want) {
		t.Errorf("missing = %q, want %q", r.Missing, want)
	}
	if !errors.Is(r.Err, failErr) {
		t.Errorf("err = %v, want the first failure", r.Err)
	}
	if b, ok := im.Get(OLL, "21"); !ok || string(b) != "oll/21.png" {
		t.Errorf("Get(OLL, 21) = %q, %v; want the object oll/21.png", b, ok)
	}
	if _, ok := im.Get(OLL, "13"); ok {
		t.Error("Get(OLL, 13) found a picture that failed to load")
	}
	if b, ok := im.Get(PLL, "H"); !ok || string(b) != "pll/H.png" {
		t.Errorf("Get(PLL, H) = %q, %v; want the object pll/H.png", b, ok)
	}
}

// Preload never fetches more than preloadConcurrency pictures at once.
func TestPreloadConcurrency(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		src := &fakeSource{delay: time.Second}
		_, r := Preload(t.Context(), src)
		if r.Loaded != 78 {
			t.Errorf("loaded %d, want 78", r.Loaded)
		}
		if src.maxRunning != preloadConcurrency {
			t.Errorf("at most %d fetches ran at once, want %d", src.maxRunning, preloadConcurrency)
		}
	})
}

// A source that never answers costs PreloadTimeout, after which every picture
// is missing.
func TestPreloadTimeout(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		src := &fakeSource{delay: time.Hour}
		start := time.Now()
		im, r := Preload(t.Context(), src)
		if took := time.Since(start); took != PreloadTimeout {
			t.Errorf("Preload took %v, want %v", took, PreloadTimeout)
		}
		if r.Loaded != 0 || im.Len() != 0 || len(r.Missing) != 78 {
			t.Errorf("loaded %d with %d missing, want none loaded", r.Loaded, len(r.Missing))
		}
		if !errors.Is(r.Err, context.DeadlineExceeded) {
			t.Errorf("err = %v, want the deadline", r.Err)
		}
	})
}

// The zero Images has no pictures.
func TestZeroImages(t *testing.T) {
	var im Images
	if _, ok := im.Get(OLL, "1"); ok || im.Len() != 0 {
		t.Error("the zero Images has a picture")
	}
}
