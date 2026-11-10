package gateway

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math/rand/v2"
	"runtime/debug"
	"slices"
	"sync"
	"sync/atomic"
	"time"
)

// BotInfo is the response of GET /gateway/bot.
type BotInfo struct {
	URL               string
	Shards            int // recommended shard count
	SessionStartLimit SessionStartLimit
}

// SessionStartLimit is how many Identify calls the bot has left.
type SessionStartLimit struct {
	Total          int
	Remaining      int
	ResetAfter     time.Duration
	MaxConcurrency int // identifies allowed per 5 s
}

// BotInfoSource fetches GET /gateway/bot. The REST client implements it.
type BotInfoSource interface {
	GatewayBot(ctx context.Context) (BotInfo, error)
}

// Handler receives every dispatch event, each on its own goroutine. Its
// context is not cancelled by shutdown, so a handler can finish answering an
// interaction. Handlers set their own timeouts.
type Handler func(ctx context.Context, ev Event)

// Options configures a Manager.
type Options struct {
	Token         string
	Intents       Intents
	Info          BotInfoSource
	Handler       Handler
	Logger        *slog.Logger
	Presence      *Presence     // initial presence, sent in Identify
	ShardCount    int           // 0 uses the count recommended by /gateway/bot
	ShutdownGrace time.Duration // longest wait for in-flight handlers; default 10 s
}

// timings holds every delay the gateway uses, so tests can shrink them.
type timings struct {
	dialTimeout       time.Duration
	helloTimeout      time.Duration
	writeTimeout      time.Duration
	backoffMin        time.Duration
	backoffMax        time.Duration
	invalidSessionMin time.Duration
	invalidSessionMax time.Duration
	identifyInterval  time.Duration
	sendWindow        time.Duration
	budgetRetry       time.Duration // floor on waits for the identify budget
	firstBeat         func(interval time.Duration) time.Duration
}

func defaultTimings() timings {
	return timings{
		dialTimeout:       30 * time.Second,
		helloTimeout:      20 * time.Second,
		writeTimeout:      10 * time.Second,
		backoffMin:        time.Second,
		backoffMax:        60 * time.Second,
		invalidSessionMin: time.Second,
		invalidSessionMax: 5 * time.Second,
		identifyInterval:  identifyInterval,
		sendWindow:        sendWindow,
		budgetRetry:       30 * time.Second,
		firstBeat:         func(interval time.Duration) time.Duration { return rand.N(interval) },
	}
}

// Manager runs every shard of the bot's gateway connection in this process.
type Manager struct {
	opts Options
	log  *slog.Logger
	t    timings

	presence  atomic.Pointer[Presence]
	ready     chan struct{}
	readyLeft atomic.Int64
	identify  *identifyLimiter

	urlMu sync.Mutex
	url   string

	budgetMu sync.Mutex
	budget   identifyBudget

	mu         sync.Mutex
	shards     []*shard
	draining   bool
	handlerCtx context.Context
	handlers   sync.WaitGroup
}

// identifyBudget tracks the daily session start limit. Reaching it gets the
// bot token reset, so the shards wait for the reset instead.
type identifyBudget struct {
	total     int
	remaining int
	resetAt   time.Time
}

// NewManager returns a Manager. Call Run to connect.
func NewManager(o Options) *Manager {
	if o.ShutdownGrace <= 0 {
		o.ShutdownGrace = 10 * time.Second
	}
	m := &Manager{
		opts:  o,
		log:   cmp.Or(o.Logger, slog.Default()),
		t:     defaultTimings(),
		ready: make(chan struct{}),
	}
	if o.Presence != nil {
		m.presence.Store(o.Presence)
	}
	return m
}

// Run connects every shard and keeps them connected until ctx is cancelled.
// It then stops delivering events, waits up to ShutdownGrace for running
// handlers, and closes each connection with code 1000. It returns nil after a
// clean shutdown, or a *CloseError if Discord closed a shard for good, even
// when that happened during shutdown. Run may be called once.
func (m *Manager) Run(ctx context.Context) error {
	if m.opts.Token == "" {
		return errors.New("gateway: Options.Token is required")
	}
	if m.opts.Info == nil {
		return errors.New("gateway: Options.Info is required")
	}

	info, err := m.opts.Info.GatewayBot(ctx)
	if err != nil {
		return fmt.Errorf("gateway: get gateway bot: %w", err)
	}
	limit := info.SessionStartLimit
	m.log.Info("gateway: session start limit",
		"total", limit.Total,
		"remaining", limit.Remaining,
		"reset_after", limit.ResetAfter,
		"max_concurrency", limit.MaxConcurrency,
		"recommended_shards", info.Shards)

	m.setURL(info.URL)
	m.budgetMu.Lock()
	m.budget = newIdentifyBudget(limit)
	m.budgetMu.Unlock()

	n := max(cmp.Or(m.opts.ShardCount, info.Shards), 1)
	maxConcurrency := max(limit.MaxConcurrency, 1)
	m.identify = newIdentifyLimiter(maxConcurrency, m.t.identifyInterval)

	shards := make([]*shard, n)
	for i := range n {
		shards[i] = newShard(m, i, n)
	}
	m.readyLeft.Store(int64(n))
	m.mu.Lock()
	m.shards = shards
	m.handlerCtx = context.WithoutCancel(ctx)
	m.mu.Unlock()

	// Shards outlive ctx: they stay connected while handlers drain.
	lifeCtx, stopShards := context.WithCancel(context.WithoutCancel(ctx))
	defer stopShards()
	fatal := make(chan error, n)
	var wg sync.WaitGroup
	wg.Go(func() { m.start(lifeCtx, shards, maxConcurrency, &wg, fatal) })

	select {
	case <-ctx.Done():
		m.log.Info("gateway: shutting down")
	case err = <-fatal:
		m.log.Error("gateway: shard closed for good, shutting down", "err", err)
	}
	m.drain()
	stopShards()
	wg.Wait()
	// A shard can be closed for good while shutdown is under way. Every shard
	// has stopped now, so its error is already in the channel.
	if err == nil {
		select {
		case err = <-fatal:
			m.log.Error("gateway: shard closed for good during shutdown", "err", err)
		default:
		}
	}
	return err
}

// start launches shards bucket by bucket, in ID order. A bucket holds
// max_concurrency shards; the next one starts once each shard in the
// current one has sent Identify.
func (m *Manager) start(ctx context.Context, shards []*shard, maxConcurrency int, wg *sync.WaitGroup, fatal chan<- error) {
	for bucket := range slices.Chunk(shards, maxConcurrency) {
		for _, s := range bucket {
			wg.Go(func() {
				if err := s.run(ctx); err != nil {
					fatal <- err
				}
			})
		}
		for _, s := range bucket {
			select {
			case <-s.identified:
			case <-ctx.Done():
				return
			}
		}
	}
}

// drain stops event delivery and waits up to ShutdownGrace for running
// handlers.
func (m *Manager) drain() {
	m.mu.Lock()
	m.draining = true
	m.mu.Unlock()

	done := make(chan struct{})
	go func() {
		m.handlers.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(m.opts.ShutdownGrace):
		m.log.Warn("gateway: handlers still running after shutdown grace", "grace", m.opts.ShutdownGrace)
	}
}

// deliver runs the Handler for one event on its own goroutine, so a slow
// handler never holds up the read loop and its heartbeat ACKs.
func (m *Manager) deliver(ev Event) {
	h := m.opts.Handler
	if h == nil {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.draining {
		m.log.Debug("gateway: dropping event during shutdown", "type", ev.Type)
		return
	}
	ctx := m.handlerCtx
	m.handlers.Go(func() {
		defer func() {
			if r := recover(); r != nil {
				m.log.Error("gateway: handler panicked", "type", ev.Type, "panic", r, "stack", string(debug.Stack()))
			}
		}()
		h(ctx, ev)
	})
}

// UpdatePresence sends op 3 on every connected shard and keeps p for later
// Identifies. A shard that is reconnecting picks it up when it identifies.
func (m *Manager) UpdatePresence(ctx context.Context, p Presence) error {
	m.presence.Store(&p)
	var errs []error
	for _, s := range m.shardList() {
		c := s.current()
		if c == nil {
			continue
		}
		if err := c.send(ctx, opPresenceUpdate, p, false); err != nil {
			errs = append(errs, fmt.Errorf("shard %d: %w", s.id, err))
		}
	}
	return errors.Join(errs...)
}

// Ready is closed once every shard has received its first READY.
func (m *Manager) Ready() <-chan struct{} { return m.ready }

// GuildCount is the number of guilds the bot is in, from READY,
// GUILD_CREATE and GUILD_DELETE across all shards.
func (m *Manager) GuildCount() int {
	n := 0
	for _, s := range m.shardList() {
		n += s.guildCount()
	}
	return n
}

func (m *Manager) shardList() []*shard {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.shards
}

func (m *Manager) shardReady() {
	if m.readyLeft.Add(-1) == 0 {
		m.log.Info("gateway: all shards ready")
		close(m.ready)
	}
}

func (m *Manager) gatewayURL() string {
	m.urlMu.Lock()
	defer m.urlMu.Unlock()
	return m.url
}

func (m *Manager) setURL(u string) {
	m.urlMu.Lock()
	defer m.urlMu.Unlock()
	m.url = u
}

// refreshURL fetches the gateway URL again after it stopped accepting
// connections.
func (m *Manager) refreshURL(ctx context.Context) {
	info, err := m.opts.Info.GatewayBot(ctx)
	if err != nil {
		m.log.Warn("gateway: refresh gateway URL", "err", err)
		return
	}
	m.setURL(info.URL)
}

func newIdentifyBudget(l SessionStartLimit) identifyBudget {
	return identifyBudget{total: l.Total, remaining: l.Remaining, resetAt: time.Now().Add(l.ResetAfter)}
}

// refill restores the full budget once the reset time has passed.
func (b *identifyBudget) refill(now time.Time) {
	if now.After(b.resetAt) && b.remaining < b.total {
		b.remaining = b.total
		b.resetAt = now.Add(24 * time.Hour)
	}
}

// waitIdentifyBudget blocks until the daily session start limit has an
// Identify left, without spending it. When none are left it waits for the
// reset, then fetches the limit again. The lock is never held while waiting,
// so other shards can still be stopped.
func (m *Manager) waitIdentifyBudget(ctx context.Context) error {
	for {
		m.budgetMu.Lock()
		m.budget.refill(time.Now())
		left := m.budget.remaining
		wait := max(time.Until(m.budget.resetAt), m.t.budgetRetry)
		m.budgetMu.Unlock()
		if left > 0 {
			return nil
		}

		m.log.Warn("gateway: daily identify limit reached, waiting for the reset", "wait", wait)
		if err := sleep(ctx, wait); err != nil {
			return err
		}
		info, err := m.opts.Info.GatewayBot(ctx)
		if err != nil {
			return fmt.Errorf("gateway: refresh session start limit: %w", err)
		}
		m.budgetMu.Lock()
		m.budget = newIdentifyBudget(info.SessionStartLimit)
		m.budgetMu.Unlock()
	}
}

// takeIdentify spends one Identify from the daily session start limit,
// reporting false when none is left. It is called right before sending, so a
// connection that fails before identifying spends nothing.
func (m *Manager) takeIdentify() bool {
	m.budgetMu.Lock()
	defer m.budgetMu.Unlock()
	m.budget.refill(time.Now())
	if m.budget.remaining <= 0 {
		return false
	}
	m.budget.remaining--
	return true
}
