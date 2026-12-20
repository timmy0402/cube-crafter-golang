package gateway

import (
	"errors"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
)

func TestIdentifyDispatchAndHeartbeat(t *testing.T) {
	fg := newFakeGateway(t)
	h := startManager(t, fg, nil)

	c := fg.accept()
	if q := c.url.Query(); q.Get("v") != "10" || q.Get("encoding") != "json" {
		t.Fatalf("connect query = %q, want v=10&encoding=json", c.url.RawQuery)
	}
	c.hello(50)

	id := decode[identifyRequest](t, c.expect(opIdentify))
	if id.Token != "test-token" {
		t.Errorf("identify token = %q", id.Token)
	}
	if id.Intents != IntentGuilds {
		t.Errorf("identify intents = %d, want %d", id.Intents, IntentGuilds)
	}
	if id.Shard != [2]int{0, 1} {
		t.Errorf("identify shard = %v, want [0 1]", id.Shard)
	}
	if id.Presence == nil || id.Presence.Status != StatusOnline {
		t.Errorf("identify presence = %+v, want status online", id.Presence)
	}
	if id.Properties.Browser != identifyName || id.Properties.OS == "" {
		t.Errorf("identify properties = %+v", id.Properties)
	}

	c.ready(fg, 1, "sess-1", "10")
	c.dispatch(5, "INTERACTION_CREATE", map[string]any{"id": "123"})

	ev := h.waitEvent(t, "INTERACTION_CREATE")
	if ev.Seq != 5 || ev.Shard != 0 || !strings.Contains(string(ev.Data), `"123"`) {
		t.Errorf("event = %+v (data %s)", ev, ev.Data)
	}
	h.waitReady(t)
	c.waitBeat("5")
}

// Only a GUILD_CREATE for a guild the shard didn't know is a join. READY also
// gives the bot's user ID.
func TestGuildCreateJoined(t *testing.T) {
	fg := newFakeGateway(t)
	h := startManager(t, fg, nil)

	c := fg.accept()
	c.hello(60_000)
	c.expect(opIdentify)
	c.ready(fg, 1, "sess-1", "1")
	h.waitEvent(t, "READY")
	if got := h.m.UserID(); got != testBotUserID {
		t.Fatalf("UserID = %d, want %d", got, testBotUserID)
	}

	steps := []struct {
		what       string
		typ        string
		d          map[string]any
		wantJoined bool
	}{
		{"filling in a guild READY listed", "GUILD_CREATE", map[string]any{"id": "1"}, false},
		{"added to a guild", "GUILD_CREATE", map[string]any{"id": "2"}, true},
		{"an outage starts", "GUILD_DELETE", map[string]any{"id": "2", "unavailable": true}, false},
		{"the outage ends", "GUILD_CREATE", map[string]any{"id": "2"}, false},
		{"removed", "GUILD_DELETE", map[string]any{"id": "2"}, false},
		{"added again", "GUILD_CREATE", map[string]any{"id": "2"}, true},
	}
	// One at a time: handlers run on their own goroutines, so events sent
	// together could arrive in any order.
	for i, st := range steps {
		seq := int64(i + 2)
		c.dispatch(seq, st.typ, st.d)
		ev := h.waitEvent(t, st.typ)
		if ev.Seq != seq || ev.Joined != st.wantJoined {
			t.Fatalf("%s: event seq %d, Joined %v; want seq %d, Joined %v", st.what, ev.Seq, ev.Joined, seq, st.wantJoined)
		}
	}
}

// A join is only told apart against the guild list of the session's READY:
// after a READY that doesn't decode, no GUILD_CREATE is one.
func TestGuildCreateAfterUndecodableReadyIsNotAJoin(t *testing.T) {
	fg := newFakeGateway(t)
	h := startManager(t, fg, nil)

	c := fg.accept()
	c.hello(60_000)
	c.expect(opIdentify)
	c.dispatch(1, "READY", map[string]any{"session_id": "sess-1", "guilds": 5}) // guilds isn't a list
	h.waitEvent(t, "READY")
	c.dispatch(2, "GUILD_CREATE", map[string]any{"id": "1"})
	if ev := h.waitEvent(t, "GUILD_CREATE"); ev.Joined {
		t.Fatal("GUILD_CREATE after an undecodable READY was marked Joined")
	}
}

func TestHeartbeatBeforeFirstDispatchSendsNull(t *testing.T) {
	fg := newFakeGateway(t)
	startManager(t, fg, nil)

	c := fg.accept()
	c.hello(20)
	c.expect(opIdentify)
	c.waitBeat("null")
}

func TestHeartbeatRequestIsAnsweredImmediately(t *testing.T) {
	fg := newFakeGateway(t)
	startManager(t, fg, nil)

	c := fg.accept()
	c.hello(60_000) // the regular beat is a minute away
	c.expect(opIdentify)
	c.ready(fg, 1, "sess-1")

	c.op(opHeartbeat, nil)
	c.waitBeat("1")
}

func TestHeartbeatRequestRestartsInterval(t *testing.T) {
	const interval = 300 * time.Millisecond
	fg := newFakeGateway(t)
	startManager(t, fg, nil)

	c := fg.accept()
	c.autoAck.Store(false) // the test sends every ACK itself
	c.hello(interval.Milliseconds())
	c.expect(opIdentify)
	c.ready(fg, 1, "sess-1")

	c.waitBeat("1") // first regular beat
	first := time.Now()
	c.op(opHeartbeatACK, nil)

	// Discord asks for a beat halfway through the interval.
	time.Sleep(interval / 2)
	c.op(opHeartbeat, nil)
	c.waitBeat("1")

	// ACK it after the next regular beat was first due. The requested beat
	// gets a full interval, so the connection must survive.
	time.Sleep(time.Until(first.Add(interval * 5 / 4)))
	c.op(opHeartbeatACK, nil)

	select {
	case <-c.beats: // the next regular beat
	case <-c.done:
		t.Fatalf("connection dropped after a requested heartbeat: %v", c.closeErr)
	case <-time.After(testTimeout):
		t.Fatal("no regular heartbeat after the requested one")
	}
}

func TestReconnectResumesOnResumeURL(t *testing.T) {
	fg := newFakeGateway(t)
	h := startManager(t, fg, nil)

	c := fg.accept()
	c.hello(60_000)
	c.expect(opIdentify)
	c.ready(fg, 1, "sess-1", "10")
	c.dispatch(3, "GUILD_CREATE", map[string]any{"id": "20"})
	c.op(opReconnect, nil)
	c.waitClosed()

	c2 := fg.accept()
	if c2.url.Path != "/resume" {
		t.Fatalf("reconnected to %q, want the resume URL", c2.url.Path)
	}
	if q := c2.url.Query(); q.Get("v") != "10" || q.Get("encoding") != "json" {
		t.Fatalf("resume query = %q", c2.url.RawQuery)
	}
	c2.hello(60_000)
	r := decode[resumeRequest](t, c2.expect(opResume))
	want := resumeRequest{Token: "test-token", SessionID: "sess-1", Seq: 3}
	if r != want {
		t.Fatalf("resume = %+v, want %+v", r, want)
	}
	c2.dispatch(4, "RESUMED", nil)
	h.waitEvent(t, "RESUMED")

	if got := h.m.GuildCount(); got != 2 {
		t.Errorf("GuildCount after resume = %d, want 2 (kept from the session)", got)
	}
}

func TestMissedACKDropsConnectionAndResumes(t *testing.T) {
	fg := newFakeGateway(t)
	startManager(t, fg, nil)

	c := fg.accept()
	c.hello(30)
	c.expect(opIdentify)
	c.ready(fg, 1, "sess-1")
	c.autoAck.Store(false)

	err := c.waitClosed()
	if code := websocket.CloseStatus(err); code == websocket.StatusNormalClosure || code == websocket.StatusGoingAway {
		t.Fatalf("zombie connection closed with %d, which would end the session", code)
	}

	c2 := fg.accept()
	if c2.url.Path != "/resume" {
		t.Fatalf("reconnected to %q, want the resume URL", c2.url.Path)
	}
	c2.hello(60_000)
	if r := decode[resumeRequest](t, c2.expect(opResume)); r.SessionID != "sess-1" || r.Seq != 1 {
		t.Fatalf("resume = %+v", r)
	}
}

func TestInvalidSession(t *testing.T) {
	tests := []struct {
		name      string
		resumable bool
		wantPath  string
		wantOp    Opcode
	}{
		{"not resumable identifies again on the gateway URL", false, "/", opIdentify},
		{"resumable resumes on the resume URL", true, "/resume", opResume},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fg := newFakeGateway(t)
			startManager(t, fg, nil)

			c := fg.accept()
			c.hello(60_000)
			c.expect(opIdentify)
			c.ready(fg, 1, "sess-1")
			c.op(opInvalidSession, tt.resumable)
			c.waitClosed()

			c2 := fg.accept()
			if c2.url.Path != tt.wantPath {
				t.Fatalf("reconnected to %q, want %q", c2.url.Path, tt.wantPath)
			}
			c2.hello(60_000)
			c2.expect(tt.wantOp)
		})
	}
}

func TestFatalCloseCodeStopsRun(t *testing.T) {
	fg := newFakeGateway(t)
	h := startManager(t, fg, nil)

	c := fg.accept()
	c.hello(60_000)
	c.expect(opIdentify)
	_ = c.ws.Close(websocket.StatusCode(4004), "Authentication failed.")

	err := h.wait() // a fatal close ends Run by itself
	ce, ok := errors.AsType[*CloseError](err)
	if !ok {
		t.Fatalf("Run returned %v, want a *CloseError", err)
	}
	if ce.Code != 4004 || ce.Shard != 0 || ce.Reason != "Authentication failed." {
		t.Fatalf("CloseError = %+v", ce)
	}
	select {
	case <-fg.conns:
		t.Fatal("client reconnected after a fatal close code")
	default:
	}
}

func TestRetryableCloseCodeReconnects(t *testing.T) {
	fg := newFakeGateway(t)
	startManager(t, fg, nil)

	c := fg.accept()
	c.hello(60_000)
	c.expect(opIdentify)
	c.ready(fg, 1, "sess-1")
	_ = c.ws.Close(websocket.StatusCode(4000), "Unknown error")

	c2 := fg.accept()
	c2.hello(60_000)
	c2.expect(opResume)
}

func TestHeartbeatsAreReadWhileWaitingToIdentify(t *testing.T) {
	const spacing = 300 * time.Millisecond
	fg := newFakeGateway(t)
	startManager(t, fg, func(_ *Options, _ *fakeInfo, tm *timings) {
		tm.identifyInterval = spacing
	})

	c := fg.accept()
	c.hello(60_000)
	c.expect(opIdentify)
	c.op(opInvalidSession, false) // the next Identify has to wait out the spacing
	c.waitClosed()

	// Many heartbeat intervals pass before the Identify slot opens. The
	// connection must read the ACKs meanwhile instead of treating itself as
	// dead.
	c2 := fg.accept()
	c2.hello(20)
	c2.waitBeat("null")
	c2.expect(opIdentify)
}

func TestIdentifyBudgetIsAwaitedBeforeDialing(t *testing.T) {
	const resetIn = 100 * time.Millisecond
	fg := newFakeGateway(t)
	start := time.Now()
	startManager(t, fg, func(_ *Options, info *fakeInfo, _ *timings) {
		info.exhaustedCalls = 1 // none left at boot; the refetch after the reset has some
		info.resetAfter = resetIn
	})

	c := fg.accept()
	if d := time.Since(start); d < resetIn*8/10 {
		t.Fatalf("connected after %v with no identifies left, want no connection before the reset (%v)", d, resetIn)
	}
	c.hello(60_000)
	c.expect(opIdentify)
}

func TestSendRejectsOversizedPayload(t *testing.T) {
	c := &connection{}
	p := PresenceRequest{Status: StatusOnline, Activities: []ActivityRequest{{Name: strings.Repeat("x", maxPayloadSize)}}}
	if err := c.send(t.Context(), opPresenceUpdate, p, false); !errors.Is(err, ErrPayloadTooLarge) {
		t.Fatalf("send = %v, want ErrPayloadTooLarge", err)
	}
}

func TestConnectURL(t *testing.T) {
	tests := []struct{ in, wantHost, wantPath string }{
		{"wss://gateway.discord.gg", "gateway.discord.gg", ""},
		{"wss://gateway-us-east1-b.discord.gg/", "gateway-us-east1-b.discord.gg", "/"},
		{"wss://gateway.discord.gg/?v=6", "gateway.discord.gg", "/"},
	}
	for _, tt := range tests {
		got, err := connectURL(tt.in)
		if err != nil {
			t.Fatal(err)
		}
		u, err := url.Parse(got)
		if err != nil {
			t.Fatal(err)
		}
		q := u.Query()
		if u.Host != tt.wantHost || u.Path != tt.wantPath || q.Get("v") != "10" || q.Get("encoding") != "json" || len(q) != 2 {
			t.Errorf("connectURL(%q) = %q", tt.in, got)
		}
	}
}
