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

// Adding a guild removes the entries that have expired or never filled, so
// the cache only holds guilds asked for within the TTL.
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
