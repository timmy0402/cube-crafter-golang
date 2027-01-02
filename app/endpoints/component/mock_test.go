package component

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"sync"
	"testing"

	"cubecrafter/app/adapter/discord"
	"cubecrafter/app/adapter/discord/gateway"
	"cubecrafter/app/domain/reminder"
	"cubecrafter/app/endpoints"
	"cubecrafter/app/usecase"
)

// The user whose timers the tests use, and the application they come from.
const (
	ownerID   = 500
	otherID   = 501
	ownerName = "cuber"
	appID     = 200
)

// edit is one edit of an original response.
type edit struct {
	appID int64
	token string
	msg   discord.MessageRequest
}

// recordingResponder records what a router sends, and what a timeout edits:
// in calls, "callback <type>", "edit" or "followup", in order. A call is
// recorded, then fails with callbackErr or editErr when set, as Discord
// refusing it would.
type recordingResponder struct {
	mu          sync.Mutex
	callbacks   []discord.InteractionCallbackRequest
	edits       []edit
	calls       []string
	callbackErr error
	editErr     error
}

func (r *recordingResponder) RespondInteraction(_ context.Context, _ int64, _ string, cb discord.InteractionCallbackRequest) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.callbacks = append(r.callbacks, cb)
	r.calls = append(r.calls, fmt.Sprintf("callback %d", cb.Type))
	return r.callbackErr
}

func (r *recordingResponder) EditOriginalResponse(_ context.Context, appID int64, token string, m discord.MessageRequest) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.edits = append(r.edits, edit{appID, token, m})
	r.calls = append(r.calls, "edit")
	return r.editErr
}

// fail makes the responder's later callbacks and edits fail with these
// errors; nil lets them succeed again.
func (r *recordingResponder) fail(callbackErr, editErr error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.callbackErr, r.editErr = callbackErr, editErr
}

func (r *recordingResponder) SendFollowup(context.Context, int64, string, discord.MessageRequest) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.calls = append(r.calls, "followup")
	return nil
}

// sent is what the router sent for one click.
type sent struct {
	calls     []string
	callbacks []discord.InteractionCallbackRequest
	edits     []edit
}

// mark returns how much has been recorded so far, for since.
func (r *recordingResponder) mark() [3]int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return [3]int{len(r.calls), len(r.callbacks), len(r.edits)}
}

// since returns what was recorded after m.
func (r *recordingResponder) since(m [3]int) sent {
	r.mu.Lock()
	defer r.mu.Unlock()
	return sent{
		calls:     slices.Clone(r.calls[m[0]:]),
		callbacks: slices.Clone(r.callbacks[m[1]:]),
		edits:     slices.Clone(r.edits[m[2]:]),
	}
}

// fakeRecordSolve answers with res and err, and records what it was asked.
// during, if set, runs inside Execute, while the timer is saving.
type fakeRecordSolve struct {
	res    usecase.RecordSolveResult
	err    error
	during func()

	mu    sync.Mutex
	got   []usecase.RecordSolveInput
	calls int
}

func (f *fakeRecordSolve) Execute(_ context.Context, in usecase.RecordSolveInput) (usecase.RecordSolveResult, error) {
	f.mu.Lock()
	f.got = append(f.got, in)
	f.calls++
	f.mu.Unlock()
	if f.during != nil {
		f.during()
	}
	return f.res, f.err
}

// fakeSyncLevelRoles records the checks asked for. onRun, when set, runs in
// each.
type fakeSyncLevelRoles struct {
	onRun func()
	got   []usecase.SyncLevelRolesInput
}

func (f *fakeSyncLevelRoles) Execute(_ context.Context, in usecase.SyncLevelRolesInput) (usecase.SyncLevelRolesResult, error) {
	if f.onRun != nil {
		f.onRun()
	}
	f.got = append(f.got, in)
	return usecase.SyncLevelRolesResult{}, nil
}

// fakeGetTrainerCase answers with res and err, and records what it was asked for.
type fakeGetTrainerCase struct {
	res usecase.TrainerCase
	err error

	gotSet, gotCase string
	calls           int
}

func (f *fakeGetTrainerCase) Execute(_ context.Context, set, caseID string) (usecase.TrainerCase, error) {
	f.gotSet, f.gotCase = set, caseID
	f.calls++
	return f.res, f.err
}

// harness is a router with every component route, as cmd/main.go wires it.
type harness struct {
	t      *testing.T
	router *endpoints.Router
	rr     *recordingResponder
}

func newHarness(t *testing.T, deps Deps) *harness {
	rr := &recordingResponder{}
	r := endpoints.NewRouter(rr, slog.New(slog.DiscardHandler))
	for _, rt := range All(deps) {
		r.Component(rt.Pattern, rt.Handler)
	}
	return &harness{t: t, router: r, rr: rr}
}

// click delivers a click on the button customID by user, with token as its
// interaction token, and returns what the router sent for it.
func (h *harness) click(customID string, user int64, token string) sent {
	h.t.Helper()
	m := h.rr.mark()
	h.router.HandleEvent(h.t.Context(), gateway.Event{Type: "INTERACTION_CREATE", Data: jsontext.Value(fmt.Sprintf(`{
		"id": "100", "application_id": "%d", "type": 3, "token": %q,
		"guild_id": "300", "channel_id": "400",
		"member": {"user": {"id": "%d", "username": %q}, "roles": ["7", "120"]},
		"data": {"component_type": 2, "id": 1, "custom_id": %q}
	}`, appID, token, user, ownerName, customID))})
	return h.rr.since(m)
}

// choose delivers user's choice of value in the menu customID, and returns
// what the router sent for it.
func (h *harness) choose(customID, value string, user int64) sent {
	h.t.Helper()
	m := h.rr.mark()
	h.router.HandleEvent(h.t.Context(), gateway.Event{Type: "INTERACTION_CREATE", Data: jsontext.Value(fmt.Sprintf(`{
		"id": "100", "application_id": "%d", "type": 3, "token": "tok",
		"guild_id": "300", "channel_id": "400",
		"member": {"user": {"id": "%d", "username": %q}},
		"data": {"component_type": 3, "id": 1, "custom_id": %q, "values": [%q]}
	}`, appID, user, ownerName, customID, value))})
	return h.rr.since(m)
}

// submit delivers user's submit of the form customID with these text inputs,
// by custom ID, each inside a Label as Discord sends them, and returns what
// the router sent for it.
func (h *harness) submit(customID string, inputs map[string]string, user int64) sent {
	h.t.Helper()
	var labels []any
	for i, id := range slices.Sorted(maps.Keys(inputs)) {
		labels = append(labels, map[string]any{
			"type": 18, "id": 2*i + 1,
			"component": map[string]any{"type": 4, "id": 2*i + 2, "custom_id": id, "value": inputs[id]},
		})
	}
	components, err := json.Marshal(labels)
	if err != nil {
		h.t.Fatal(err)
	}
	m := h.rr.mark()
	h.router.HandleEvent(h.t.Context(), gateway.Event{Type: "INTERACTION_CREATE", Data: jsontext.Value(fmt.Sprintf(`{
		"id": "100", "application_id": "%d", "type": 5, "token": "tok",
		"guild_id": "300", "channel_id": "400",
		"member": {"user": {"id": "%d", "username": %q}},
		"data": {"custom_id": %q, "components": %s}
	}`, appID, user, ownerName, customID, components))})
	return h.rr.since(m)
}

// modal returns the form of the single type-9 callback.
func (s sent) modal(t *testing.T) discord.ModalRequest {
	t.Helper()
	s.wantCalls(t, "callback 9")
	if s.callbacks[0].Modal == nil {
		t.Fatal("type 9 with no form")
	}
	return *s.callbacks[0].Modal
}

// fakeSetReminder parses the input as the use case does, and answers with err
// instead when it is set. It records what it was asked.
type fakeSetReminder struct {
	err error
	got []usecase.SetReminderInput
}

func (f *fakeSetReminder) Execute(_ context.Context, in usecase.SetReminderInput) (reminder.Schedule, error) {
	f.got = append(f.got, in)
	if f.err != nil {
		return reminder.Schedule{}, f.err
	}
	return reminder.ParseSchedule(in.Time, in.Timezone)
}

// wantCalls checks the order of what the router sent.
func (s sent) wantCalls(t *testing.T, want ...string) {
	t.Helper()
	if !slices.Equal(s.calls, want) {
		t.Fatalf("router sent %q, want %q", s.calls, want)
	}
}

// update returns the message of the single type-7 callback.
func (s sent) update(t *testing.T) discord.MessageRequest {
	t.Helper()
	s.wantCalls(t, "callback 7")
	if s.callbacks[0].Data == nil {
		t.Fatal("type 7 with no message")
	}
	return *s.callbacks[0].Data
}

// ephemeral checks that the router answered with only this private line.
func (s sent) ephemeral(t *testing.T, content string) {
	t.Helper()
	s.wantCalls(t, "callback 4")
	d := s.callbacks[0].Data
	if d == nil || d.Content != content || d.Flags&discord.MessageFlagEphemeral == 0 || d.Components != nil || d.Embeds != nil {
		t.Errorf("reply = %+v, want only %q, ephemeral", d, content)
	}
}
