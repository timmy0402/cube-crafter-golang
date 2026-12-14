package endpoints

import (
	"context"
	"encoding/json/jsontext"
	"fmt"
	"log/slog"
	"slices"
	"sync"
	"testing"

	"cubecrafter/app/adapter/discord"
	"cubecrafter/app/adapter/discord/gateway"
)

// sentReply is one interaction callback the router sent.
type sentReply struct {
	interactionID int64
	token         string
	reply         discord.InteractionCallbackRequest
}

// sentEdit is one edit of an interaction's reply the router sent.
type sentEdit struct {
	appID int64
	token string
	msg   discord.MessageRequest
}

// fakeResponder records the callbacks, edits and follow-ups it is asked to
// send, and in calls their order: "callback <type>", "edit" or "followup".
type fakeResponder struct {
	mu        sync.Mutex
	replies   []sentReply
	edits     []sentEdit
	followups []sentEdit
	calls     []string
	err       error // returned by RespondInteraction
	editErr   error // returned by EditOriginalResponse
	followErr error // returned by SendFollowup
}

func (f *fakeResponder) SendFollowup(_ context.Context, appID int64, token string, m discord.MessageRequest) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.followups = append(f.followups, sentEdit{appID, token, m})
	f.calls = append(f.calls, "followup")
	return f.followErr
}

func (f *fakeResponder) RespondInteraction(_ context.Context, id int64, token string, r discord.InteractionCallbackRequest) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.replies = append(f.replies, sentReply{id, token, r})
	f.calls = append(f.calls, fmt.Sprintf("callback %d", r.Type))
	return f.err
}

func (f *fakeResponder) EditOriginalResponse(_ context.Context, appID int64, token string, m discord.MessageRequest) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.edits = append(f.edits, sentEdit{appID, token, m})
	f.calls = append(f.calls, "edit")
	return f.editErr
}

// order returns the calls the router made, in order.
func (f *fakeResponder) order() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.calls)
}

// onlyEdit returns the single edit the router sent, failing otherwise.
func (f *fakeResponder) onlyEdit(t *testing.T) sentEdit {
	t.Helper()
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.edits) != 1 {
		t.Fatalf("router sent %d edits, want 1: %+v", len(f.edits), f.edits)
	}
	return f.edits[0]
}

func (f *fakeResponder) sent() []sentReply {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]sentReply(nil), f.replies...)
}

// onlyReply returns the single callback the router sent, failing otherwise.
func (f *fakeResponder) onlyReply(t *testing.T) sentReply {
	t.Helper()
	sent := f.sent()
	if len(sent) != 1 {
		t.Fatalf("router sent %d replies, want 1: %+v", len(sent), sent)
	}
	return sent[0]
}

// commandLog is one call to fakeCommandLogger.
type commandLog struct {
	name   string
	ctxErr error // the context's error when the write ran
}

// fakeCommandLogger sends each logged command on calls.
type fakeCommandLogger struct {
	calls chan commandLog
	err   error
}

func newFakeCommandLogger(err error) *fakeCommandLogger {
	return &fakeCommandLogger{calls: make(chan commandLog, 10), err: err}
}

func (f *fakeCommandLogger) LogCommand(ctx context.Context, name string) error {
	f.calls <- commandLog{name, ctx.Err()}
	return f.err
}

func discardLogger() *slog.Logger { return slog.New(slog.DiscardHandler) }

// commandEvent is an INTERACTION_CREATE for a slash command with this data,
// used in a guild.
func commandEvent(data string) gateway.Event {
	return interactionEvent(discord.InteractionApplicationCommand, data)
}

// componentEvent is an INTERACTION_CREATE for a click on the button with this
// custom ID, in a guild.
func componentEvent(customID string) gateway.Event {
	return interactionEvent(discord.InteractionComponent, fmt.Sprintf(`{"custom_id": %q, "component_type": 2}`, customID))
}

func interactionEvent(typ discord.InteractionType, data string) gateway.Event {
	d := fmt.Sprintf(`{
		"id": "100", "application_id": "200", "type": %d, "token": "tok",
		"guild_id": "300", "channel_id": "400",
		"member": {"user": {"id": "500", "username": "cuber"}},
		"data": %s
	}`, typ, data)
	return gateway.Event{Type: "INTERACTION_CREATE", Data: jsontext.Value(d)}
}

// contentReply is a public text reply, for handlers in tests.
func contentReply(content string) *discord.InteractionCallbackRequest {
	return &discord.InteractionCallbackRequest{
		Type: discord.CallbackChannelMessage,
		Data: &discord.MessageRequest{Content: content},
	}
}
