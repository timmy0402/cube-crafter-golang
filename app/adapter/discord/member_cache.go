package discord

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"sync"
	"time"

	"cubecrafter/app/usecase"
)

// GuildSource fetches a guild's name and the user IDs of its members.
// *Service is one.
type GuildSource interface {
	GuildName(ctx context.Context, guildID int64) (string, error)
	GuildMemberIDs(ctx context.Context, guildID int64) ([]int64, error)
}

var (
	_ GuildSource          = (*Service)(nil)
	_ usecase.MemberSource = (*MemberCache)(nil)
)

// ErrMemberCacheStopped is wrapped by the error of every fetch that Stop cut
// short or refused.
var ErrMemberCacheStopped = errors.New("discord: member cache stopped for shutdown")

// MemberCache keeps each guild's name and member IDs for ttl after fetching
// them, so a leaderboard asked for again soon after makes no request. It
// satisfies usecase.MemberSource. Create it with NewMemberCache.
type MemberCache struct {
	src     GuildSource
	ttl     time.Duration
	now     func() time.Time
	stopped context.Context // done once Stop is called
	stop    context.CancelCauseFunc

	mu     sync.Mutex // guards guilds, and each entry's guild, fetched and callers
	guilds map[int64]*cachedGuild
}

// cachedGuild is one guild in the cache.
type cachedGuild struct {
	// fetch is held while the guild is fetched, so callers asking for the
	// same guild at once wait for one fetch instead of each making their own.
	fetch sync.Mutex

	guild   usecase.Guild
	fetched time.Time // zero until a fetch succeeds
	// callers counts the calls to GuildMembers using this entry. An entry in
	// use is never swept, so the fetch running on it fills the entry that the
	// next caller for its guild finds.
	callers int
}

// NewMemberCache returns a cache that fetches from src and keeps what it
// fetched for ttl.
func NewMemberCache(src GuildSource, ttl time.Duration) *MemberCache {
	stopped, stop := context.WithCancelCause(context.Background())
	return &MemberCache{
		src:     src,
		ttl:     ttl,
		now:     time.Now,
		stopped: stopped,
		stop:    stop,
		guilds:  make(map[int64]*cachedGuild),
	}
}

// Stop cuts short every fetch in flight and makes later fetches fail at once,
// each with an error that wraps ErrMemberCacheStopped. A guild already cached
// is still returned. Command handlers run on a context that shutdown doesn't
// cancel, so without Stop a long fetch could outlast the shutdown grace and
// leave its "thinking…" reply unanswered. Stop may be called more than once.
func (c *MemberCache) Stop() { c.stop(ErrMemberCacheStopped) }

// GuildMembers returns the guild's name and member IDs: from the cache when
// they were fetched less than ttl ago, otherwise from src. A failed fetch
// isn't kept. The IDs are shared between callers, who must not change them.
func (c *MemberCache) GuildMembers(ctx context.Context, guildID int64) (usecase.Guild, error) {
	e := c.hold(guildID)
	defer c.release(e)
	e.fetch.Lock()
	defer e.fetch.Unlock()
	if g, ok := c.fresh(e); ok {
		return g, nil
	}

	if c.stopped.Err() != nil {
		return usecase.Guild{}, context.Cause(c.stopped)
	}
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	unwatch := context.AfterFunc(c.stopped, func() { cancel(context.Cause(c.stopped)) })
	defer unwatch()

	g, err := c.fetchGuild(ctx, guildID)
	if err != nil {
		if cause := context.Cause(ctx); errors.Is(cause, ErrMemberCacheStopped) {
			err = fmt.Errorf("%w: %w", cause, err)
		}
		return usecase.Guild{}, err
	}
	c.mu.Lock()
	e.guild, e.fetched = g, c.now()
	c.mu.Unlock()
	return g, nil
}

// fetchGuild asks src for the guild's name, then its member IDs.
func (c *MemberCache) fetchGuild(ctx context.Context, guildID int64) (usecase.Guild, error) {
	name, err := c.src.GuildName(ctx, guildID)
	if err != nil {
		return usecase.Guild{}, err
	}
	ids, err := c.src.GuildMemberIDs(ctx, guildID)
	if err != nil {
		return usecase.Guild{}, err
	}
	return usecase.Guild{Name: name, MemberIDs: ids}, nil
}

// hold returns the guild's entry, adding an empty one if it has none, and
// counts the caller on it until release. Before adding an entry it sweeps out
// every entry that no call is using and that isn't live: expired, or never
// filled. An entry being fetched is in use, so it is never swept, and the
// sweep never waits on a fetch. Sweeps happen only when a guild that isn't in
// the map is asked for, so an expired entry can stay until then; it is
// fetched again before it is used.
func (c *MemberCache) hold(guildID int64) *cachedGuild {
	c.mu.Lock()
	defer c.mu.Unlock()
	e, ok := c.guilds[guildID]
	if !ok {
		now := c.now()
		maps.DeleteFunc(c.guilds, func(_ int64, e *cachedGuild) bool {
			return e.callers == 0 && !c.liveAt(e, now)
		})
		e = &cachedGuild{}
		c.guilds[guildID] = e
	}
	e.callers++
	return e
}

// release ends a caller's use of an entry.
func (c *MemberCache) release(e *cachedGuild) {
	c.mu.Lock()
	defer c.mu.Unlock()
	e.callers--
}

// fresh returns the entry's guild if it was fetched less than ttl ago.
func (c *MemberCache) fresh(e *cachedGuild) (usecase.Guild, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.liveAt(e, c.now()) {
		return usecase.Guild{}, false
	}
	return e.guild, true
}

// liveAt reports whether the entry holds a fetch less than ttl old at now. An
// entry never filled is not live. c.mu must be held.
func (c *MemberCache) liveAt(e *cachedGuild, now time.Time) bool {
	return !e.fetched.IsZero() && now.Before(e.fetched.Add(c.ttl))
}
