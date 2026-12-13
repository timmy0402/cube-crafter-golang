package discord

import (
	"errors"
	"maps"
	"slices"
	"sync"
	"testing"
	"time"

	"cubecrafter/app/usecase"
)

// testTTL is the cache lifetime in these tests.
const testTTL = 5 * time.Minute

// newTestCache returns a cache over src whose clock starts at a fixed time and
// moves only when the returned func is called.
func newTestCache(src GuildSource) (*MemberCache, func(time.Duration)) {
	c := NewMemberCache(src, testTTL)
	now := time.Date(2026, 12, 13, 12, 0, 0, 0, time.UTC)
	var mu sync.Mutex
	c.now = func() time.Time {
		mu.Lock()
		defer mu.Unlock()
		return now
	}
	return c, func(d time.Duration) {
		mu.Lock()
		defer mu.Unlock()
		now = now.Add(d)
	}
}

func clubSource() *fakeGuildSource {
	return &fakeGuildSource{
		names: map[int64]string{1: "Cube Club", 2: "Speed Lab"},
		ids:   map[int64][]int64{1: {10, 20, 30}, 2: {40}},
	}
}

func wantGuild(t *testing.T, got usecase.Guild, name string, ids ...int64) {
	t.Helper()
	if got.Name != name || !slices.Equal(got.MemberIDs, ids) {
		t.Errorf("guild = %+v, want %s with %v", got, name, ids)
	}
}

// A second call within the TTL makes no request; once the TTL has passed the
// guild is fetched again.
func TestMemberCacheKeepsGuildForTTL(t *testing.T) {
	src := clubSource()
	c, advance := newTestCache(src)

	for _, step := range []time.Duration{0, testTTL - time.Second} {
		advance(step)
		g, err := c.GuildMembers(t.Context(), 1)
		if err != nil {
			t.Fatal(err)
		}
		wantGuild(t, g, "Cube Club", 10, 20, 30)
		if names, ids := src.calls(); names != 1 || ids != 1 {
			t.Fatalf("after %v: fetched the name %d and the members %d times, want once each", step, names, ids)
		}
	}

	advance(time.Second) // exactly the TTL since the fetch
	if _, err := c.GuildMembers(t.Context(), 1); err != nil {
		t.Fatal(err)
	}
	if names, ids := src.calls(); names != 2 || ids != 2 {
		t.Fatalf("after the TTL: fetched the name %d and the members %d times, want twice each", names, ids)
	}
}

func TestMemberCacheGuildsAreSeparate(t *testing.T) {
	src := clubSource()
	c, _ := newTestCache(src)

	g1, err1 := c.GuildMembers(t.Context(), 1)
	g2, err2 := c.GuildMembers(t.Context(), 2)
	if err := errors.Join(err1, err2); err != nil {
		t.Fatal(err)
	}
	wantGuild(t, g1, "Cube Club", 10, 20, 30)
	wantGuild(t, g2, "Speed Lab", 40)
	if _, ids := src.calls(); ids != 2 {
		t.Errorf("fetched members %d times, want once per guild", ids)
	}
}

// A failed fetch isn't kept: the next call tries again.
func TestMemberCacheDoesNotKeepErrors(t *testing.T) {
	src := clubSource()
	c, _ := newTestCache(src)
	down := errors.New("discord: GET /guilds/{guild}/members: 503")

	src.setErr(down)
	if _, err := c.GuildMembers(t.Context(), 1); !errors.Is(err, down) {
		t.Fatalf("GuildMembers = %v, want the source's error", err)
	}
	src.setErr(nil)
	g, err := c.GuildMembers(t.Context(), 1)
	if err != nil {
		t.Fatal(err)
	}
	wantGuild(t, g, "Cube Club", 10, 20, 30)
	if names, _ := src.calls(); names != 2 {
		t.Errorf("fetched the name %d times, want 2: the failure must not be kept", names)
	}
}

// Callers asking for one guild at once wait for a single fetch.
func TestMemberCacheConcurrentCallersFetchOnce(t *testing.T) {
	const callers = 10
	src := clubSource()
	src.gate = make(chan struct{})
	src.entered = make(chan struct{}, callers) // room for every caller, should the lock fail
	c, _ := newTestCache(src)

	var wg sync.WaitGroup
	results := make([]usecase.Guild, callers)
	errs := make([]error, callers)
	for i := range callers {
		wg.Go(func() { results[i], errs[i] = c.GuildMembers(t.Context(), 1) })
	}
	<-src.entered                     // one fetch is running
	time.Sleep(50 * time.Millisecond) // give the others time to reach it
	close(src.gate)
	wg.Wait()

	if err := errors.Join(errs...); err != nil {
		t.Fatal(err)
	}
	for _, g := range results {
		wantGuild(t, g, "Cube Club", 10, 20, 30)
	}
	if names, ids := src.calls(); names != 1 || ids != 1 {
		t.Errorf("fetched the name %d and the members %d times, want once each", names, ids)
	}
}

// Adding a guild that isn't in the cache removes the entries that have
// expired or never filled. Until then an expired entry stays, but it is
// fetched again before it is used.
func TestMemberCacheRemovesStaleEntries(t *testing.T) {
	src := clubSource()
	c, advance := newTestCache(src)

	if _, err := c.GuildMembers(t.Context(), 1); err != nil {
		t.Fatal(err)
	}
	src.setErr(errors.New("down"))
	if _, err := c.GuildMembers(t.Context(), 3); err == nil {
		t.Fatal("GuildMembers(3) = nil error, want the source's error")
	}
	src.setErr(nil)
	advance(testTTL)
	if _, err := c.GuildMembers(t.Context(), 2); err != nil {
		t.Fatal(err)
	}

	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.guilds) != 1 || c.guilds[2] == nil {
		t.Errorf("cache holds guilds %v, want only 2", slices.Sorted(maps.Keys(c.guilds)))
	}
}

// A fetch in progress, whether the first one or a refresh after the TTL,
// keeps its entry when another guild is added. The next caller for its guild
// then gets that fetch's result instead of starting a second fetch.
func TestMemberCacheKeepsEntryBeingFetched(t *testing.T) {
	for _, refresh := range []bool{false, true} {
		name := "first fetch"
		if refresh {
			name = "refresh"
		}
		t.Run(name, func(t *testing.T) {
			src := clubSource()
			c, advance := newTestCache(src)
			if refresh {
				if _, err := c.GuildMembers(t.Context(), 1); err != nil {
					t.Fatal(err)
				}
				advance(testTTL)
			}
			_, before := src.calls()
			src.gate, src.gateGuild = make(chan struct{}), 1
			src.entered = make(chan struct{}, 2) // room for a second fetch, should one start

			var wg sync.WaitGroup
			wg.Go(func() {
				if _, err := c.GuildMembers(t.Context(), 1); err != nil {
					t.Error(err)
				}
			})
			// Guild 1 is being fetched. Adding guild 2 now sweeps the map.
			<-src.entered
			if _, err := c.GuildMembers(t.Context(), 2); err != nil {
				t.Fatal(err)
			}
			close(src.gate)
			wg.Wait()

			g, err := c.GuildMembers(t.Context(), 1)
			if err != nil {
				t.Fatal(err)
			}
			wantGuild(t, g, "Cube Club", 10, 20, 30)
			if _, ids := src.calls(); ids-before != 2 {
				t.Errorf("fetched members %d times, want 2: guild 1 once and guild 2 once", ids-before)
			}
		})
	}
}

// Stop cuts a fetch in flight short and refuses later fetches, each with an
// error wrapping ErrMemberCacheStopped, so the command can still answer before
// shutdown ends.
func TestMemberCacheStop(t *testing.T) {
	src := clubSource()
	src.gate = make(chan struct{}) // closed only at cleanup: the fetch ends when its context does
	src.entered = make(chan struct{}, 1)
	t.Cleanup(func() { close(src.gate) })
	c, _ := newTestCache(src)

	errc := make(chan error, 1)
	go func() {
		_, err := c.GuildMembers(t.Context(), 1)
		errc <- err
	}()
	<-src.entered
	c.Stop()
	select {
	case err := <-errc:
		if !errors.Is(err, ErrMemberCacheStopped) {
			t.Fatalf("fetch in flight = %v, want ErrMemberCacheStopped", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Stop didn't cut the fetch in flight short")
	}

	names, ids := src.calls()
	if _, err := c.GuildMembers(t.Context(), 2); !errors.Is(err, ErrMemberCacheStopped) {
		t.Errorf("fetch after Stop = %v, want ErrMemberCacheStopped", err)
	}
	if n, i := src.calls(); n != names || i != ids {
		t.Errorf("a fetch after Stop reached the source (%d name and %d member calls)", n-names, i-ids)
	}
}
