package gateway

import (
	"cmp"
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"
)

const testTimeout = 5 * time.Second

// fakeGateway is a websocket server that plays Discord's side of a scripted
// conversation. Each test drives the connections it accepts.
type fakeGateway struct {
	t     *testing.T
	srv   *httptest.Server
	conns chan *fakeConn
}

func newFakeGateway(t *testing.T) *fakeGateway {
	t.Helper()
	fg := &fakeGateway{t: t, conns: make(chan *fakeConn, 16)}
	fg.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ws, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		fg.conns <- newFakeConn(t, ws, r.URL)
	}))
	t.Cleanup(fg.srv.Close)
	return fg
}

// url returns the server's websocket URL for path.
func (fg *fakeGateway) url(path string) string {
	return "ws" + strings.TrimPrefix(fg.srv.URL, "http") + path
}

// accept returns the next connection the client opened.
func (fg *fakeGateway) accept() *fakeConn {
	fg.t.Helper()
	select {
	case c := <-fg.conns:
		return c
	case <-time.After(testTimeout):
		fg.t.Fatal("client did not connect")
		return nil
	}
}

// clientRequest is a payload received from the client.
type clientRequest struct {
	Op Opcode         `json:"op"`
	D  jsontext.Value `json:"d"`
}

// serverResponse is a payload sent to the client.
type serverResponse struct {
	Op Opcode `json:"op"`
	D  any    `json:"d"`
	S  *int64 `json:"s,omitzero"`
	T  string `json:"t,omitempty"`
}

// fakeConn is one accepted client connection. Heartbeats are ACKed
// automatically while autoAck is set and are kept apart from other payloads.
type fakeConn struct {
	t       *testing.T
	ws      *websocket.Conn
	url     *url.URL
	autoAck atomic.Bool
	msgs    chan clientRequest
	beats   chan clientRequest

	done     chan struct{} // closed when the connection ends
	closeErr error         // the read error that ended it; valid after done
	closedAt time.Time     // valid after done
}

func newFakeConn(t *testing.T, ws *websocket.Conn, u *url.URL) *fakeConn {
	c := &fakeConn{
		t:     t,
		ws:    ws,
		url:   u,
		msgs:  make(chan clientRequest, 64),
		beats: make(chan clientRequest, 256),
		done:  make(chan struct{}),
	}
	c.autoAck.Store(true)
	t.Cleanup(func() { _ = ws.CloseNow() })
	go c.readLoop()
	return c
}

func (c *fakeConn) readLoop() {
	defer close(c.done)
	for {
		_, data, err := c.ws.Read(context.Background())
		if err != nil {
			c.closeErr, c.closedAt = err, time.Now()
			return
		}
		var m clientRequest
		if json.Unmarshal(data, &m) != nil {
			continue
		}
		if m.Op == opHeartbeat {
			select {
			case c.beats <- m:
			default:
			}
			if c.autoAck.Load() {
				c.send(serverResponse{Op: opHeartbeatACK})
			}
			continue
		}
		c.msgs <- m
	}
}

func (c *fakeConn) send(m serverResponse) {
	b, err := json.Marshal(m)
	if err != nil {
		panic(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), testTimeout)
	defer cancel()
	_ = c.ws.Write(ctx, websocket.MessageText, b)
}

func (c *fakeConn) hello(intervalMS int64) {
	c.send(serverResponse{Op: opHello, D: map[string]any{"heartbeat_interval": intervalMS}})
}

func (c *fakeConn) op(op Opcode, d any) { c.send(serverResponse{Op: op, D: d}) }

func (c *fakeConn) dispatch(seq int64, typ string, d any) {
	c.send(serverResponse{Op: opDispatch, D: d, S: new(seq), T: typ})
}

// expect returns the next non-heartbeat payload and fails unless it has op.
func (c *fakeConn) expect(op Opcode) clientRequest {
	c.t.Helper()
	select {
	case m := <-c.msgs:
		if m.Op != op {
			c.t.Fatalf("got op %d (d=%s), want op %d", m.Op, m.D, op)
		}
		return m
	case <-c.done:
		c.t.Fatalf("connection closed while waiting for op %d: %v", op, c.closeErr)
	case <-time.After(testTimeout):
		c.t.Fatalf("timed out waiting for op %d", op)
	}
	return clientRequest{}
}

// waitBeat waits for a heartbeat whose d is want.
func (c *fakeConn) waitBeat(want string) {
	c.t.Helper()
	deadline := time.After(testTimeout)
	for {
		select {
		case m := <-c.beats:
			if string(m.D) == want {
				return
			}
		case <-deadline:
			c.t.Fatalf("no heartbeat with d=%s", want)
		}
	}
}

// waitClosed waits for the client to end the connection and returns the
// server-side read error, which carries the close code if there was one.
func (c *fakeConn) waitClosed() error {
	c.t.Helper()
	select {
	case <-c.done:
		return c.closeErr
	case <-time.After(testTimeout):
		c.t.Fatal("client did not close the connection")
		return nil
	}
}

// testBotUserID is the bot's user ID in every READY the fake sends.
const testBotUserID = 900

// ready sends READY with the given guild IDs (as strings, like Discord).
func (c *fakeConn) ready(fg *fakeGateway, seq int64, sessionID string, guildIDs ...string) {
	guilds := make([]map[string]any, 0, len(guildIDs))
	for _, id := range guildIDs {
		guilds = append(guilds, map[string]any{"id": id, "unavailable": true})
	}
	c.dispatch(seq, "READY", map[string]any{
		"session_id":         sessionID,
		"resume_gateway_url": fg.url("/resume"),
		"guilds":             guilds,
		"user":               map[string]any{"id": "900", "username": "Cube Crafter", "bot": true},
	})
}

// fakeInfo answers GET /gateway/bot.
type fakeInfo struct {
	mu             sync.Mutex
	url            string
	shards         int
	maxConcurrency int
	remaining      int
	exhaustedCalls int           // this many calls, from the first, report no identifies left
	resetAfter     time.Duration // 0 means an hour
	calls          int
}

func (f *fakeInfo) GatewayBot(context.Context) (BotInfo, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls++
	remaining := f.remaining
	if f.calls <= f.exhaustedCalls {
		remaining = 0
	}
	return BotInfo{
		URL:    f.url,
		Shards: f.shards,
		SessionStartLimit: SessionStartLimit{
			Total:          1000,
			Remaining:      remaining,
			ResetAfter:     cmp.Or(f.resetAfter, time.Hour),
			MaxConcurrency: f.maxConcurrency,
		},
	}, nil
}

func testTimings() timings {
	return timings{
		dialTimeout:       testTimeout,
		helloTimeout:      testTimeout,
		writeTimeout:      testTimeout,
		backoffMin:        5 * time.Millisecond,
		backoffMax:        20 * time.Millisecond,
		invalidSessionMin: 5 * time.Millisecond,
		invalidSessionMax: 10 * time.Millisecond,
		identifyInterval:  10 * time.Millisecond,
		sendWindow:        time.Minute,
		budgetRetry:       10 * time.Millisecond,
		// No random early beat, so tests control when heartbeats happen.
		firstBeat: func(interval time.Duration) time.Duration { return interval },
	}
}

// errRunHung is returned by harness.wait when Run never returns.
var errRunHung = errors.New("Run did not return")

// harness runs a Manager against a fakeGateway.
type harness struct {
	m      *Manager
	events chan Event
	cancel context.CancelFunc
	done   chan struct{} // closed when Run returns
	err    error         // Run's result; valid after done
}

// wait waits for Run to return on its own and returns its error.
func (h *harness) wait() error {
	select {
	case <-h.done:
		return h.err
	case <-time.After(3 * testTimeout):
		return errRunHung
	}
}

// stop cancels Run's context and returns its error.
func (h *harness) stop() error {
	h.cancel()
	return h.wait()
}

type setupFunc func(o *Options, info *fakeInfo, t *timings)

func startManager(t *testing.T, fg *fakeGateway, setup setupFunc) *harness {
	t.Helper()
	info := &fakeInfo{url: fg.url("/"), shards: 1, maxConcurrency: 1, remaining: 1000}
	events := make(chan Event, 256)
	o := Options{
		Token:    "test-token",
		Intents:  IntentGuilds,
		Info:     info,
		Logger:   slog.New(slog.DiscardHandler),
		Presence: &PresenceRequest{Status: StatusOnline},
		Handler:  func(_ context.Context, ev Event) { events <- ev },
	}
	tm := testTimings()
	if setup != nil {
		setup(&o, info, &tm)
	}
	m := NewManager(o)
	m.t = tm

	ctx, cancel := context.WithCancel(context.Background())
	h := &harness{m: m, events: events, cancel: cancel, done: make(chan struct{})}
	go func() {
		defer close(h.done)
		h.err = m.Run(ctx)
	}()
	t.Cleanup(func() {
		if err := h.stop(); errors.Is(err, errRunHung) {
			t.Error(err)
		}
	})
	return h
}

// waitEvent returns the next delivered event of type typ, skipping others.
func (h *harness) waitEvent(t *testing.T, typ string) Event {
	t.Helper()
	deadline := time.After(testTimeout)
	for {
		select {
		case ev := <-h.events:
			if ev.Type == typ {
				return ev
			}
		case <-deadline:
			t.Fatalf("no %s event delivered", typ)
		}
	}
}

func (h *harness) waitReady(t *testing.T) {
	t.Helper()
	select {
	case <-h.m.Ready():
	case <-time.After(testTimeout):
		t.Fatal("Ready() was not closed")
	}
}

// waitFor polls cond until it holds, failing the test after testTimeout.
func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(testTimeout)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(time.Millisecond)
	}
}

func decode[T any](t *testing.T, m clientRequest) T {
	t.Helper()
	var v T
	if err := json.Unmarshal(m.D, &v); err != nil {
		t.Fatalf("decode %s: %v", m.D, err)
	}
	return v
}
