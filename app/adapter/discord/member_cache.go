package discord

import (
	"context"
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

// MemberCache keeps each guild's name and member IDs for ttl after fetching
// them, so a leaderboard asked for again soon after makes no request. It
// satisfies usecase.MemberSource. Create it with NewMemberCache.
type MemberCache struct {
	src GuildSource
	ttl time.Duration
	now func() time.Time

	mu     sync.Mutex // guards guilds, and each entry's guild and fetched
	guilds map[int64]*cachedGuild
}

// cachedGuild is one guild in the cache.
type cachedGuild struct {
	// fetch is held while the guild is fetched, so callers asking for the
	// same guild at once wait for one fetch instead of each making their own.
	fetch sync.Mutex

	guild   usecase.Guild
	fetched time.Time // zero until a fetch succeeds
}

// NewMemberCache returns a cache that fetches from src and keeps what it
// fetched for ttl.
func NewMemberCache(src GuildSource, ttl time.Duration) *MemberCache {
	return &MemberCache{
		src:    src,
		ttl:    ttl,
		now:    time.Now,
		guilds: make(map[int64]*cachedGuild),
	}
}

// GuildMembers returns the guild's name and member IDs: from the cache when
// they were fetched less than ttl ago, otherwise from src. A failed fetch
// isn't kept. The IDs are shared between callers, who must not change them.
func (c *MemberCache) GuildMembers(ctx context.Context, guildID int64) (usecase.Guild, error) {
	e := c.entry(guildID)
	e.fetch.Lock()
	defer e.fetch.Unlock()
	if g, ok := c.fresh(e); ok {
		return g, nil
	}

	name, err := c.src.GuildName(ctx, guildID)
	if err != nil {
		return usecase.Guild{}, err
	}
	ids, err := c.src.GuildMemberIDs(ctx, guildID)
	if err != nil {
		return usecase.Guild{}, err
	}
	g := usecase.Guild{Name: name, MemberIDs: ids}
	c.mu.Lock()
	e.guild, e.fetched = g, c.now()
	c.mu.Unlock()
	return g, nil
}

// entry returns the guild's entry, adding an empty one if it has none. Before
// adding one it removes every entry that is expired or was never filled, so
// the map only holds guilds asked for within ttl. A removed entry whose fetch
// is still running finishes for its own callers; a later caller starts anew.
func (c *MemberCache) entry(guildID int64) *cachedGuild {
	c.mu.Lock()
	defer c.mu.Unlock()
	if e, ok := c.guilds[guildID]; ok {
		return e
	}
	now := c.now()
	maps.DeleteFunc(c.guilds, func(_ int64, e *cachedGuild) bool { return !c.liveAt(e, now) })
	e := &cachedGuild{}
	c.guilds[guildID] = e
	return e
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
