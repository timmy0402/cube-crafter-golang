package gateway

import (
	"context"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"
)

func TestShutdownDrainsHandlersThenClosesWith1000(t *testing.T) {
	fg := newFakeGateway(t)
	started := make(chan struct{})
	var handlerDone atomic.Pointer[time.Time]
	h := startManager(t, fg, func(o *Options, _ *fakeInfo, _ *timings) {
		o.Handler = func(_ context.Context, ev Event) {
			if ev.Type != "INTERACTION_CREATE" {
				return
			}
			close(started)
			time.Sleep(200 * time.Millisecond)
			handlerDone.Store(new(time.Now()))
		}
	})

	c := fg.accept()
	c.hello(60_000)
	c.expect(opIdentify)
	c.ready(fg, 1, "sess-1")
	c.dispatch(2, "INTERACTION_CREATE", map[string]any{"id": "1"})
	<-started

	if err := h.stop(); err != nil {
		t.Fatalf("Run returned %v, want nil", err)
	}
	err := c.waitClosed()
	if code := websocket.CloseStatus(err); code != websocket.StatusNormalClosure {
		t.Fatalf("closed with %d (%v), want 1000", code, err)
	}
	done := handlerDone.Load()
	if done == nil {
		t.Fatal("Run returned before the in-flight handler finished")
	}
	if c.closedAt.Before(*done) {
		t.Fatal("connection closed before the in-flight handler finished")
	}
}

func TestGuildCountFollowsGuildEvents(t *testing.T) {
	fg := newFakeGateway(t)
	h := startManager(t, fg, nil)

	c := fg.accept()
	c.hello(60_000)
	c.expect(opIdentify)
	c.ready(fg, 1, "sess-1", "1", "2")
	c.dispatch(2, "GUILD_CREATE", map[string]any{"id": "3", "name": "new guild"})
	c.dispatch(3, "GUILD_DELETE", map[string]any{"id": "1", "unavailable": true}) // outage
	c.dispatch(4, "GUILD_DELETE", map[string]any{"id": "2"})                      // removed

	h.waitEvent(t, "GUILD_DELETE")
	h.waitEvent(t, "GUILD_DELETE")
	if got := h.m.GuildCount(); got != 2 {
		t.Fatalf("GuildCount = %d, want 2", got)
	}
}

func TestGuildCountKeptUntilReadyAfterReidentify(t *testing.T) {
	fg := newFakeGateway(t)
	h := startManager(t, fg, nil)

	c := fg.accept()
	c.hello(60_000)
	c.expect(opIdentify)
	c.ready(fg, 1, "sess-1", "1", "2")
	c.op(opInvalidSession, false)
	c.waitClosed()

	// The session is gone and no READY has arrived yet: the last known count
	// stays.
	c2 := fg.accept()
	if got := h.m.GuildCount(); got != 2 {
		t.Fatalf("GuildCount before READY = %d, want 2 (the last known count)", got)
	}

	c2.hello(60_000)
	c2.expect(opIdentify)
	c2.ready(fg, 1, "sess-2", "1")
	h.waitEvent(t, "READY")
	h.waitEvent(t, "READY")
	if got := h.m.GuildCount(); got != 1 {
		t.Fatalf("GuildCount after READY = %d, want 1 (replaced by READY)", got)
	}
}

func TestShardsIdentifyInBuckets(t *testing.T) {
	const spacing = 100 * time.Millisecond
	fg := newFakeGateway(t)
	h := startManager(t, fg, func(_ *Options, info *fakeInfo, tm *timings) {
		info.shards = 2
		info.maxConcurrency = 1
		tm.identifyInterval = spacing
	})

	c0 := fg.accept()
	c0.hello(60_000)
	id0 := decode[identifyData](t, c0.expect(opIdentify))
	at0 := time.Now()

	c1 := fg.accept()
	c1.hello(60_000)
	id1 := decode[identifyData](t, c1.expect(opIdentify))
	gap := time.Since(at0)

	if id0.Shard != [2]int{0, 2} || id1.Shard != [2]int{1, 2} {
		t.Fatalf("shards identified as %v then %v, want [0 2] then [1 2]", id0.Shard, id1.Shard)
	}
	if gap < spacing*8/10 {
		t.Fatalf("second identify came %v after the first, want about %v", gap, spacing)
	}

	select {
	case <-h.m.Ready():
		t.Fatal("Ready() closed before every shard had READY")
	default:
	}
	c0.ready(fg, 1, "sess-0", "1")
	c1.ready(fg, 1, "sess-1", "2")
	h.waitReady(t)
	if got := h.m.GuildCount(); got != 2 {
		t.Fatalf("GuildCount = %d, want 2", got)
	}
}

func TestUpdatePresenceSendsOp3(t *testing.T) {
	fg := newFakeGateway(t)
	h := startManager(t, fg, nil)

	c := fg.accept()
	c.hello(60_000)
	c.expect(opIdentify)
	c.ready(fg, 1, "sess-1")
	h.waitReady(t)

	err := h.m.UpdatePresence(t.Context(), Presence{
		Status:     StatusIdle,
		Activities: []Activity{{Name: "/daily", Type: ActivityWatching}},
	})
	if err != nil {
		t.Fatal(err)
	}
	m := c.expect(opPresenceUpdate)
	for _, want := range []string{`"status":"idle"`, `"since":null`, `"afk":false`, `"name":"/daily"`, `"type":3`} {
		if !strings.Contains(string(m.D), want) {
			t.Errorf("presence %s is missing %s", m.D, want)
		}
	}
}

func TestRunRequiresTokenAndInfo(t *testing.T) {
	tests := []struct {
		name string
		opts Options
	}{
		{"no token", Options{Info: &fakeInfo{}}},
		{"no info source", Options{Token: "t"}},
	}
	for _, tt := range tests {
		if err := NewManager(tt.opts).Run(t.Context()); err == nil {
			t.Errorf("%s: Run returned nil, want an error", tt.name)
		}
	}
}

func TestFatalCloseDuringShutdownIsReturned(t *testing.T) {
	fg := newFakeGateway(t)
	started, release := make(chan struct{}), make(chan struct{})
	releaseHandler := sync.OnceFunc(func() { close(release) })
	h := startManager(t, fg, func(o *Options, _ *fakeInfo, _ *timings) {
		o.Handler = func(_ context.Context, ev Event) {
			if ev.Type != "INTERACTION_CREATE" {
				return
			}
			close(started)
			<-release
		}
	})
	t.Cleanup(releaseHandler) // runs before the harness stops Run

	c := fg.accept()
	c.hello(60_000)
	c.expect(opIdentify)
	c.ready(fg, 1, "sess-1")
	c.dispatch(2, "INTERACTION_CREATE", map[string]any{"id": "1"})
	<-started

	// Shut down. The running handler keeps the shard connected while Run
	// waits for it.
	stopped := make(chan error, 1)
	go func() { stopped <- h.stop() }()
	waitFor(t, "shutdown to start", func() bool {
		h.m.mu.Lock()
		defer h.m.mu.Unlock()
		return h.m.draining
	})

	// Discord closes the shard for good before the handler finishes.
	_ = c.ws.Close(websocket.StatusCode(4004), "Authentication failed.")
	waitFor(t, "the shard to disconnect", func() bool { return h.m.shardList()[0].current() == nil })
	releaseHandler()

	err := <-stopped
	if ce, ok := errors.AsType[*CloseError](err); !ok || ce.Code != 4004 {
		t.Fatalf("Run returned %v, want a *CloseError with code 4004", err)
	}
}

func TestWaitIdentifyBudgetWaitsOutExhaustedBudget(t *testing.T) {
	const resetIn = 50 * time.Millisecond
	info := &fakeInfo{remaining: 5}
	m := NewManager(Options{Token: "t", Info: info})
	m.t = testTimings()
	m.budget = identifyBudget{total: 1000, remaining: 0, resetAt: time.Now().Add(resetIn)}

	start := time.Now()
	if err := m.waitIdentifyBudget(t.Context()); err != nil {
		t.Fatal(err)
	}
	if d := time.Since(start); d < resetIn*8/10 {
		t.Fatalf("returned after %v with no budget left, want a wait of about %v", d, resetIn)
	}
	if info.calls != 1 {
		t.Fatalf("GatewayBot called %d times, want 1", info.calls)
	}
	if m.budget.remaining != 5 {
		t.Fatalf("remaining = %d, want 5 (waiting spends nothing)", m.budget.remaining)
	}
	if !m.takeIdentify() || m.budget.remaining != 4 {
		t.Fatalf("after takeIdentify remaining = %d, want 4", m.budget.remaining)
	}
}

func TestWaitIdentifyBudgetStopsOnCancel(t *testing.T) {
	m := NewManager(Options{Token: "t", Info: &fakeInfo{}})
	m.t = testTimings()
	m.budget = identifyBudget{total: 1000, remaining: 0, resetAt: time.Now().Add(time.Hour)}

	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Millisecond)
	defer cancel()
	if err := m.waitIdentifyBudget(ctx); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("waitIdentifyBudget = %v, want DeadlineExceeded", err)
	}
}

func TestTakeIdentify(t *testing.T) {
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
		info := &fakeInfo{}
		m := NewManager(Options{Token: "t", Info: info})
		m.budget = identifyBudget{total: 1000, remaining: tt.remaining, resetAt: time.Now().Add(tt.resetAt)}

		if ok := m.takeIdentify(); ok != tt.wantOK || m.budget.remaining != tt.wantRemaining {
			t.Errorf("%s: takeIdentify = %v with %d left, want %v with %d left",
				tt.name, ok, m.budget.remaining, tt.wantOK, tt.wantRemaining)
		}
		if info.calls != 0 {
			t.Errorf("%s: GatewayBot called %d times, want 0", tt.name, info.calls)
		}
	}
}
