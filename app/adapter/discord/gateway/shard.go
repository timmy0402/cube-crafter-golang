package gateway

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"log/slog"
	"math/rand/v2"
	"net/url"
	"runtime"
	"sync"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"
)

// ErrPayloadTooLarge is returned for a payload over Discord's 4096-byte limit.
// It is caught before sending, because Discord answers one by closing the
// connection with 4002.
var ErrPayloadTooLarge = errors.New("gateway: payload exceeds 4096 bytes")

// readLimit caps one received message. coder/websocket's 32 KiB default is
// too small for READY or a large GUILD_CREATE.
const readLimit = 32 << 20

// maxDialFailures is how many dials in a row may fail before the shard stops
// trusting the URL it is using: a resume URL is dropped in favor of a fresh
// Identify, and the cached gateway URL is fetched again.
const maxDialFailures = 3

// identifyName goes in Identify's browser and device properties.
const identifyName = "cubecrafter"

// dialError marks a failure to open the websocket at all.
type dialError struct{ err error }

func (e *dialError) Error() string { return "gateway: dial: " + e.err.Error() }
func (e *dialError) Unwrap() error { return e.err }

// session is what READY gives the shard to resume with. The zero value means
// there is no session, so the shard identifies.
type session struct {
	id        string
	resumeURL string
	// guildsKnown is true once this session's READY filled the guild set.
	// Until then a GUILD_CREATE can't be told apart from a join, so none is
	// reported as one.
	guildsKnown bool
}

func (se session) resumable() bool { return se.id != "" && se.resumeURL != "" }

// shard is one gateway session, kept across the connections it reconnects
// through.
//
// Its run goroutine dials, reads and reconnects, so most of a shard's state
// is touched by that goroutine alone. The fields are grouped by who else
// reaches them.
type shard struct {
	id, count int
	m         *Manager
	log       *slog.Logger

	// Owned by the run goroutine, so not locked. A connection gets its own
	// copy to resume with.
	session session

	// Shared with the connection's heartbeat and handshake goroutines.
	seq atomic.Int64 // last dispatch sequence number; 0 means none yet

	// Shared with callers of UpdatePresence and GuildCount.
	mu     sync.Mutex
	conn   *connection // set after READY or RESUMED, nil otherwise
	guilds map[int64]struct{}

	identified     chan struct{} // closed once the first Identify is sent
	markIdentified func()
	markReady      func()
}

func newShard(m *Manager, id, count int) *shard {
	s := &shard{
		id:         id,
		count:      count,
		m:          m,
		log:        m.log.With("shard", id),
		guilds:     make(map[int64]struct{}),
		identified: make(chan struct{}),
	}
	s.markIdentified = sync.OnceFunc(func() { close(s.identified) })
	s.markReady = sync.OnceFunc(m.shardReady)
	return s
}

// run connects and reconnects until ctx ends, returning nil, or until Discord
// closes with a code that retrying cannot fix, returning a *CloseError.
func (s *shard) run(ctx context.Context) error {
	// setup timing
	t := &s.m.t
	backoff := t.backoffMin
	dialFailures := 0
	for {
		resuming, healthy, err := s.connect(ctx)
		act := classify(err)
		// Checked before ctx, so a close that retrying cannot fix still
		// reaches Run when it arrives during shutdown.
		if act == actFatal {
			return newCloseError(s.id, err)
		}
		if ctx.Err() != nil {
			return nil
		}
		if healthy {
			backoff = t.backoffMin
		}
		if _, ok := errors.AsType[*dialError](err); ok {
			dialFailures++
		} else {
			dialFailures = 0
		}

		delay := jitter(backoff)
		switch act {
		case actReidentify:
			s.log.Warn("gateway: session invalidated, identifying again", "err", err)
			s.resetSession()
			delay = max(delay, between(t.invalidSessionMin, t.invalidSessionMax))
		default:
			s.log.Info("gateway: connection lost, reconnecting", "err", err, "resume", resuming)
			if dialFailures >= maxDialFailures {
				dialFailures = 0
				if resuming {
					s.log.Warn("gateway: resume URL unreachable, identifying again")
					s.resetSession()
				} else {
					s.m.refreshURL(ctx)
				}
			}
		}

		if sleep(ctx, delay) != nil {
			return nil
		}
		backoff = min(backoff*2, t.backoffMax)
	}
}

// connect runs one websocket connection from dial to close. It reports
// whether it tried to resume, whether the session became healthy (READY or
// RESUMED arrived), and the error that ended it.
func (s *shard) connect(lifeCtx context.Context) (resuming, healthy bool, err error) {
	t := &s.m.t
	// Resume on the session's own URL when there is a session, otherwise
	// Identify on the cached gateway URL.
	sess := s.session
	resuming = sess.resumable()
	rawURL := sess.resumeURL
	if !resuming {
		rawURL = s.m.gatewayURL()
		// The daily Identify limit can mean hours of waiting. Wait before
		// dialing, so no connection sits open meanwhile.
		if err := s.m.waitIdentifyBudget(lifeCtx); err != nil {
			return false, false, err
		}
	}
	u, err := connectURL(rawURL)
	if err != nil {
		return resuming, false, &dialError{err}
	}

	dialCtx, cancel := context.WithTimeout(lifeCtx, t.dialTimeout)
	ws, _, err := websocket.Dial(dialCtx, u, nil)
	cancel()
	if err != nil {
		return resuming, false, &dialError{err}
	}
	ws.SetReadLimit(readLimit)

	c := newConnection(s, ws)
	shutdownDone := make(chan struct{})
	stopShutdown := context.AfterFunc(lifeCtx, func() {
		defer close(shutdownDone)
		c.end(errShutdown)
	})

	err = c.serve(sess)

	if !stopShutdown() {
		<-shutdownDone // let the close-1000 handshake finish
	}
	c.end(err)
	c.wg.Wait()
	s.detach(c)
	return resuming, c.healthy, err
}

// resetSession drops the session so the shard identifies again. The guild set
// is kept: GuildCount reports the last known count until READY replaces it.
func (s *shard) resetSession() {
	s.session = session{}
	s.seq.Store(0)
}

func (s *shard) onReady(c *connection, r readyResponse) {
	s.session = session{id: r.SessionID, resumeURL: r.ResumeGatewayURL, guildsKnown: true}

	s.mu.Lock()
	clear(s.guilds)
	for _, g := range r.Guilds {
		s.guilds[g.ID] = struct{}{}
	}
	s.conn = c
	n := len(s.guilds)
	s.mu.Unlock()
	s.m.userID.Store(r.User.ID)

	c.healthy = true
	s.log.Info("gateway: ready", "guilds", n)
	s.markReady()
}

func (s *shard) onResumed(c *connection) {
	s.mu.Lock()
	s.conn = c
	s.mu.Unlock()

	c.healthy = true
	s.log.Info("gateway: resumed", "seq", s.seq.Load())
}

// trackGuild keeps the guild set current. A GUILD_DELETE with unavailable set
// is an outage, not a removal, so the guild stays counted. It reports whether
// a GUILD_CREATE is a join: a guild the set didn't hold. READY puts every
// guild in the set, so the GUILD_CREATEs that fill them in, or end an outage,
// aren't joins.
func (s *shard) trackGuild(created bool, g guildResponse) (joined bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	switch {
	case created:
		_, known := s.guilds[g.ID]
		s.guilds[g.ID] = struct{}{}
		return !known && !g.Unavailable
	case !g.Unavailable:
		delete(s.guilds, g.ID)
	}
	return false
}

func (s *shard) guildCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.guilds)
}

// current returns the healthy connection, or nil between connections.
func (s *shard) current() *connection {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.conn
}

func (s *shard) detach(c *connection) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.conn == c {
		s.conn = nil
	}
}

// lastSeq is the heartbeat's d: the last sequence number, or null before any
// dispatch has arrived.
func (s *shard) lastSeq() *int64 {
	if seq := s.seq.Load(); seq > 0 {
		return new(seq)
	}
	return nil
}

// connection is one websocket between Hello and close.
type connection struct {
	s  *shard
	ws *websocket.Conn

	// ctx ends, with the reason as its cause, when the connection must close.
	// It is never passed to Read: coder/websocket closes the connection
	// abruptly when a Read context ends, which would skip the close-1000
	// handshake on shutdown. Reads are unblocked by closing the connection.
	ctx    context.Context
	cancel context.CancelCauseFunc

	limit   *sendLimiter
	acked   atomic.Bool // shared by the read loop and the heartbeat goroutine
	healthy bool        // READY or RESUMED arrived; run goroutine only
	beatNow chan struct{}
	wg      sync.WaitGroup
}

func newConnection(s *shard, ws *websocket.Conn) *connection {
	ctx, cancel := context.WithCancelCause(context.Background())
	return &connection{
		s:       s,
		ws:      ws,
		ctx:     ctx,
		cancel:  cancel,
		limit:   newSendLimiter(sendLimit, heartbeatReserved, s.m.t.sendWindow),
		beatNow: make(chan struct{}, 1),
	}
}

// end closes the connection for the given reason. Only shutdown sends close
// code 1000, which ends the session. Every other reason drops the TCP
// connection without a close frame, so the session stays resumable.
// The first reason given wins.
func (c *connection) end(cause error) {
	c.cancel(cause)
	if errors.Is(cause, errShutdown) {
		_ = c.ws.Close(websocket.StatusNormalClosure, "shutting down")
		return
	}
	_ = c.ws.CloseNow()
}

// serve runs Hello, starts heartbeating, resumes sess or identifies when
// there is none, and reads until the connection ends. It returns why the
// connection ended.
//
// The handshake runs beside the read loop because an Identify can wait
// several seconds for its max_concurrency slot. Reading meanwhile keeps
// heartbeat ACKs and Discord's heartbeat requests (op 1) handled.
func (c *connection) serve(sess session) error {
	interval, err := c.readHello()
	if err != nil {
		return c.causeOr(err)
	}
	c.wg.Go(func() { c.heartbeat(interval) })
	c.wg.Go(func() {
		if err := c.handshake(sess); err != nil && c.ctx.Err() == nil {
			c.end(err)
		}
	})
	return c.readLoop()
}

// causeOr prefers the reason the client gave for closing the connection over
// the read error that closing produced.
func (c *connection) causeOr(err error) error {
	if cause := context.Cause(c.ctx); cause != nil {
		return cause
	}
	return err
}

func (c *connection) readHello() (time.Duration, error) {
	ctx, cancel := context.WithTimeout(context.Background(), c.s.m.t.helloTimeout)
	defer cancel()
	_, data, err := c.ws.Read(ctx)
	if err != nil {
		return 0, fmt.Errorf("gateway: read hello: %w", err)
	}
	var p payloadResponse
	if err := json.Unmarshal(data, &p, decodeOpts); err != nil {
		return 0, fmt.Errorf("gateway: decode hello: %w", err)
	}
	if p.Op != opHello {
		return 0, fmt.Errorf("gateway: expected hello (op 10), got op %d", p.Op)
	}
	var h helloResponse
	if err := json.Unmarshal(p.D, &h, decodeOpts); err != nil {
		return 0, fmt.Errorf("gateway: decode hello: %w", err)
	}
	if h.HeartbeatInterval <= 0 {
		return 0, fmt.Errorf("gateway: hello has heartbeat_interval %d", h.HeartbeatInterval)
	}
	return time.Duration(h.HeartbeatInterval) * time.Millisecond, nil
}

// handshake sends Resume for sess, or Identify when sess is not resumable.
func (c *connection) handshake(sess session) error {
	s, m := c.s, c.s.m
	if sess.resumable() {
		seq := s.seq.Load()
		s.log.Info("gateway: resuming", "seq", seq)
		return c.send(c.ctx, opResume, resumeRequest{Token: m.opts.Token, SessionID: sess.id, Seq: seq}, false)
	}

	// Discord counts max_concurrency when the Identify arrives, so the wait
	// for a slot comes right before sending.
	if err := m.identify.wait(c.ctx, s.id); err != nil {
		return err
	}
	if !m.budget.take() {
		return errIdentifyBudget
	}
	s.log.Info("gateway: identifying")
	defer s.markIdentified()
	return c.send(c.ctx, opIdentify, identifyRequest{
		Token:   m.opts.Token,
		Intents: m.opts.Intents,
		Properties: identifyPropertiesRequest{
			OS:      runtime.GOOS,
			Browser: identifyName,
			Device:  identifyName,
		},
		Shard:    [2]int{s.id, s.count},
		Presence: m.presence.Load(),
	}, false)
}

// heartbeat sends the first beat after a random share of the interval, then
// one per interval after the latest beat, including beats Discord asked for
// with op 1. A beat with no ACK since the previous one means the connection
// is a zombie, so it is dropped and resumed.
func (c *connection) heartbeat(interval time.Duration) {
	timer := time.NewTimer(c.s.m.t.firstBeat(interval))
	defer timer.Stop()
	c.acked.Store(true)
	for {
		select {
		case <-c.ctx.Done():
			return
		case <-timer.C:
			if !c.acked.Load() {
				c.s.log.Warn("gateway: heartbeat not acknowledged, reconnecting")
				c.end(errZombie)
				return
			}
		case <-c.beatNow: // Discord asked for a beat now (op 1)
		}

		// Whichever kind of beat this is, the next one, and the check for
		// this one's ACK, come a full interval later.
		timer.Reset(interval)
		c.acked.Store(false)
		if err := c.send(c.ctx, opHeartbeat, c.s.lastSeq(), true); err != nil {
			if c.ctx.Err() == nil {
				c.end(fmt.Errorf("gateway: send heartbeat: %w", err))
			}
			return
		}
	}
}

func (c *connection) readLoop() error {
	for {
		_, data, err := c.ws.Read(context.Background())
		if err != nil {
			return c.causeOr(err)
		}
		if err := c.handle(data); err != nil {
			return err
		}
	}
}

// handle processes one received payload. A non-nil error ends the connection.
func (c *connection) handle(data []byte) error {
	var p payloadResponse
	if err := json.Unmarshal(data, &p, decodeOpts); err != nil {
		c.s.log.Warn("gateway: dropping undecodable payload", "err", err)
		return nil
	}
	switch p.Op {
	case opDispatch:
		c.dispatch(p)
	case opHeartbeat:
		select {
		case c.beatNow <- struct{}{}:
		default: // a requested beat is already pending
		}
	case opHeartbeatACK:
		c.acked.Store(true)
	case opReconnect:
		return errReconnect
	case opInvalidSession:
		var resumable bool
		if err := json.Unmarshal(p.D, &resumable, decodeOpts); err == nil && resumable {
			return errInvalidSessionResumable
		}
		return errInvalidSession
	case opHello:
		// Only valid as the first payload, which readHello consumed.
	default:
		c.s.log.Debug("gateway: ignoring payload", "op", p.Op)
	}
	return nil
}

func (c *connection) dispatch(p payloadResponse) {
	s := c.s
	if p.S != nil {
		s.seq.Store(*p.S)
	}

	var joined bool
	switch p.T {
	case "READY":
		var r readyResponse
		if err := json.Unmarshal(p.D, &r, decodeOpts); err != nil {
			s.log.Error("gateway: undecodable READY", "err", err)
			break
		}
		s.onReady(c, r)
	case "RESUMED":
		s.onResumed(c)
	case "GUILD_CREATE", "GUILD_DELETE":
		var g guildResponse
		if err := json.Unmarshal(p.D, &g, decodeOpts); err != nil {
			s.log.Warn("gateway: undecodable guild event", "type", p.T, "err", err)
			break
		}
		// After a READY that didn't decode, the set lacks the session's guilds,
		// and each GUILD_CREATE filling one in would look like a join.
		joined = s.trackGuild(p.T == "GUILD_CREATE", g) && s.session.guildsKnown
	}

	s.m.deliver(Event{Shard: s.id, Seq: s.seq.Load(), Type: p.T, Data: p.D, Joined: joined})
}

// send encodes and writes one payload, within the connection's send limit.
// Writes get their own timeout and are never cut short by ctx: an aborted
// write would close the connection.
func (c *connection) send(ctx context.Context, op Opcode, d any, heartbeat bool) error {
	b, err := json.Marshal(payloadRequest{Op: op, D: d})
	if err != nil {
		return fmt.Errorf("gateway: encode op %d: %w", op, err)
	}
	if len(b) > maxPayloadSize {
		return fmt.Errorf("%w: op %d is %d bytes", ErrPayloadTooLarge, op, len(b))
	}
	if err := c.limit.wait(ctx, heartbeat); err != nil {
		return err
	}
	wctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), c.s.m.t.writeTimeout)
	defer cancel()
	return c.ws.Write(wctx, websocket.MessageText, b)
}

// connectURL adds the version and encoding query parameters Discord expects
// on every gateway URL, including the resume URL.
func connectURL(raw string) (string, error) {
	u, err := url.Parse(raw)
	if err != nil {
		return "", err
	}
	q := u.Query()
	q.Set("v", APIVersion)
	q.Set("encoding", "json")
	u.RawQuery = q.Encode()
	return u.String(), nil
}

// jitter returns a random duration in [0, d).
func jitter(d time.Duration) time.Duration {
	if d <= 0 {
		return 0
	}
	return rand.N(d)
}

// between returns a random duration in [lo, hi).
func between(lo, hi time.Duration) time.Duration {
	return lo + jitter(hi-lo)
}
