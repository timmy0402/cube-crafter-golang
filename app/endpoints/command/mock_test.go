package command

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"testing"

	"cubecrafter/app/adapter/discord"
	"cubecrafter/app/adapter/discord/gateway"
	"cubecrafter/app/domain/puzzle"
	"cubecrafter/app/domain/reminder"
	"cubecrafter/app/endpoints"
	"cubecrafter/app/endpoints/session"
	"cubecrafter/app/usecase"
)

// The user every test interaction comes from.
const (
	testUserID   = 500
	testUsername = "cuber"
)

// commandIn is a slash command interaction from the test user, with these
// options.
func commandIn(name string, opts ...discord.CommandOption) *discord.Interaction {
	return &discord.Interaction{
		Type: discord.InteractionApplicationCommand,
		User: discord.User{ID: testUserID, Username: testUsername},
		Data: discord.CommandData{Name: name, Options: opts},
	}
}

// strOpt is a string option as Discord sends it.
func strOpt(name, v string) discord.CommandOption {
	return discord.CommandOption{Name: name, Type: discord.OptionString, Value: rawJSON(v)}
}

// intOpt is an integer option as Discord sends it.
func intOpt(name string, v int64) discord.CommandOption {
	return discord.CommandOption{Name: name, Type: discord.OptionInteger, Value: rawJSON(v)}
}

// rawJSON encodes v as an option's raw value. It panics on an error, which
// only invalid UTF-8 in a test's own string could cause.
func rawJSON(v any) jsontext.Value {
	b, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return b
}

// run calls the handler and fails the test on an error or a missing message.
func run(t *testing.T, c Command, in *discord.Interaction) *discord.MessageRequest {
	t.Helper()
	reply, err := c.Handler(t.Context(), in)
	if err != nil {
		t.Fatal(err)
	}
	if reply == nil || reply.Type != discord.CallbackChannelMessage || reply.Data == nil {
		t.Fatalf("reply = %+v, want a channel message", reply)
	}
	return reply.Data
}

// wantText checks a text reply's content and who sees it.
func wantText(t *testing.T, msg *discord.MessageRequest, content string, ephemeral bool) {
	t.Helper()
	if msg.Content != content || len(msg.Embeds) != 0 {
		t.Errorf("reply = %q with %d embeds, want %q", msg.Content, len(msg.Embeds), content)
	}
	if got := msg.Flags&discord.MessageFlagEphemeral != 0; got != ephemeral {
		t.Errorf("ephemeral = %v, want %v", got, ephemeral)
	}
}

// wantEmbed checks that the reply is one public embed and returns it.
func wantEmbed(t *testing.T, msg *discord.MessageRequest) discord.EmbedRequest {
	t.Helper()
	if msg.Flags&discord.MessageFlagEphemeral != 0 {
		t.Error("reply is ephemeral, want it public")
	}
	if len(msg.Embeds) != 1 {
		t.Fatalf("reply has %d embeds, want 1", len(msg.Embeds))
	}
	return msg.Embeds[0]
}

// optionNamed returns the definition's option called name.
func optionNamed(t *testing.T, d discord.ApplicationCommandRequest, name string) discord.CommandOptionRequest {
	t.Helper()
	for _, o := range d.Options {
		if o.Name == name {
			return o
		}
	}
	t.Fatalf("/%s has no option %q", d.Name, name)
	return discord.CommandOptionRequest{}
}

type fakeSolveHistory struct {
	res       usecase.SolveHistoryResult
	err       error
	gotUser   int64
	gotPuzzle puzzle.Puzzle
}

func (f *fakeSolveHistory) Execute(_ context.Context, discordID int64, p puzzle.Puzzle) (usecase.SolveHistoryResult, error) {
	f.gotUser, f.gotPuzzle = discordID, p
	return f.res, f.err
}

type fakePersonalBests struct {
	res       usecase.PersonalBestsResult
	err       error
	gotPuzzle puzzle.Puzzle
}

func (f *fakePersonalBests) Execute(_ context.Context, _ int64, p puzzle.Puzzle) (usecase.PersonalBestsResult, error) {
	f.gotPuzzle = p
	return f.res, f.err
}

type fakeDeleteSolve struct {
	err   error
	got   usecase.DeleteSolveInput
	calls int
}

func (f *fakeDeleteSolve) Execute(_ context.Context, in usecase.DeleteSolveInput) error {
	f.got = in
	f.calls++
	return f.err
}

type fakeAdjustSolve struct {
	res   usecase.AdjustSolveResult
	err   error
	got   usecase.AdjustSolveInput
	calls int
}

func (f *fakeAdjustSolve) Execute(_ context.Context, in usecase.AdjustSolveInput) (usecase.AdjustSolveResult, error) {
	f.got = in
	f.calls++
	return f.res, f.err
}

type fakeGetScramble struct {
	res       usecase.Scramble
	err       error
	gotPuzzle puzzle.Puzzle
}

func (f *fakeGetScramble) Execute(_ context.Context, p puzzle.Puzzle) (usecase.Scramble, error) {
	f.gotPuzzle = p
	return f.res, f.err
}

type fakeGetSessions struct {
	res       []string
	err       error
	gotPuzzle puzzle.Puzzle
	gotCount  int
	calls     int
}

func (f *fakeGetSessions) Execute(_ context.Context, p puzzle.Puzzle, n int) ([]string, error) {
	f.gotPuzzle, f.gotCount = p, n
	f.calls++
	return f.res, f.err
}

type fakeSolveScramble struct {
	res         usecase.SolveScrambleResult
	err         error
	gotPuzzle   puzzle.Puzzle
	gotScramble string
}

func (f *fakeSolveScramble) Execute(_ context.Context, p puzzle.Puzzle, scramble string) (usecase.SolveScrambleResult, error) {
	f.gotPuzzle, f.gotScramble = p, scramble
	return f.res, f.err
}

type fakeCheckSolution struct {
	solved bool
	err    error
	got    usecase.CheckSolutionInput
	calls  int
}

func (f *fakeCheckSolution) Execute(_ context.Context, in usecase.CheckSolutionInput) (bool, error) {
	f.got = in
	f.calls++
	return f.solved, f.err
}

type fakeLeaderboard struct {
	res      usecase.LeaderboardResult
	err      error
	gotGuild int64
	calls    int
}

func (f *fakeLeaderboard) Execute(_ context.Context, guildID int64) (usecase.LeaderboardResult, error) {
	f.gotGuild = guildID
	f.calls++
	return f.res, f.err
}

type fakeStartDaily struct {
	res   usecase.StartDailyResult
	err   error
	gotID int64
}

func (f *fakeStartDaily) Execute(_ context.Context, discordID int64) (usecase.StartDailyResult, error) {
	f.gotID = discordID
	return f.res, f.err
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

type fakeShowReminder struct {
	r     reminder.Reminder
	ok    bool
	err   error
	gotID int64
}

func (f *fakeShowReminder) Execute(_ context.Context, discordID int64) (reminder.Reminder, bool, error) {
	f.gotID = discordID
	return f.r, f.ok, f.err
}

type fakeDisableReminder struct {
	found bool
	err   error
	gotID int64
}

func (f *fakeDisableReminder) Execute(_ context.Context, discordID int64) (bool, error) {
	f.gotID = discordID
	return f.found, f.err
}

// fakeEnableLevelRoles answers with res and err.
type fakeEnableLevelRoles struct {
	res      usecase.EnableLevelRolesResult
	err      error
	gotGuild int64
	calls    int
}

func (f *fakeEnableLevelRoles) Execute(_ context.Context, guildID int64) (usecase.EnableLevelRolesResult, error) {
	f.gotGuild = guildID
	f.calls++
	return f.res, f.err
}

// fakeDisableLevelRoles answers with res and err.
type fakeDisableLevelRoles struct {
	res      usecase.DisableLevelRolesResult
	err      error
	gotGuild int64
	calls    int
}

func (f *fakeDisableLevelRoles) Execute(_ context.Context, guildID int64) (usecase.DisableLevelRolesResult, error) {
	f.gotGuild = guildID
	f.calls++
	return f.res, f.err
}

// fakeSyncLevelRoles records the checks asked for, and fails with err.
type fakeSyncLevelRoles struct {
	err error
	got []usecase.SyncLevelRolesInput
}

func (f *fakeSyncLevelRoles) Execute(_ context.Context, in usecase.SyncLevelRolesInput) (usecase.SyncLevelRolesResult, error) {
	f.got = append(f.got, in)
	return usecase.SyncLevelRolesResult{}, f.err
}

// recordingResponder records what a router sends: in calls, "callback <type>",
// "edit" or "followup", in order.
type recordingResponder struct {
	mu        sync.Mutex
	callbacks []discord.InteractionCallbackRequest
	edits     []discord.MessageRequest
	followups []discord.MessageRequest
	calls     []string
}

func (r *recordingResponder) SendFollowup(_ context.Context, _ int64, _ string, m discord.MessageRequest) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.followups = append(r.followups, m)
	r.calls = append(r.calls, "followup")
	return nil
}

func (r *recordingResponder) RespondInteraction(_ context.Context, _ int64, _ string, cb discord.InteractionCallbackRequest) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.callbacks = append(r.callbacks, cb)
	r.calls = append(r.calls, fmt.Sprintf("callback %d", cb.Type))
	return nil
}

func (r *recordingResponder) EditOriginalResponse(_ context.Context, _ int64, _ string, m discord.MessageRequest) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.edits = append(r.edits, m)
	r.calls = append(r.calls, "edit")
	return nil
}

// testGuildID is the server that route's interactions come from.
const testGuildID = 300

// route delivers c, with options as Discord sends them (a JSON array), to a
// router that has only c, as used in server testGuildID, and returns what the
// router sent.
func route(t *testing.T, c Command, options string) *recordingResponder {
	t.Helper()
	return routeInteraction(t, c, fmt.Sprintf(`{
		"id": "100", "application_id": "200", "type": 2, "token": "tok",
		"guild_id": "%d", "channel_id": "400",
		"member": {"user": {"id": "%d", "username": %q}},
		"data": {"id": "1", "name": %q, "type": 1, "options": %s}
	}`, testGuildID, testUserID, testUsername, c.Definition.Name, options))
}

// routeDM is route for c used in a DM, with no options: Discord sends the user
// in "user" and no guild.
func routeDM(t *testing.T, c Command) *recordingResponder {
	t.Helper()
	return routeInteraction(t, c, fmt.Sprintf(`{
		"id": "100", "application_id": "200", "type": 2, "token": "tok",
		"channel_id": "400",
		"user": {"id": "%d", "username": %q},
		"data": {"id": "1", "name": %q, "type": 1}
	}`, testUserID, testUsername, c.Definition.Name))
}

// routeInteraction delivers an INTERACTION_CREATE with this data to a router
// that has only c, and returns what the router sent.
func routeInteraction(t *testing.T, c Command, data string) *recordingResponder {
	t.Helper()
	rr := &recordingResponder{}
	r := endpoints.NewRouter(rr, slog.New(slog.DiscardHandler))
	for key, h := range c.Routes() {
		r.Command(key, h)
	}
	r.HandleEvent(t.Context(), gateway.Event{Type: "INTERACTION_CREATE", Data: jsontext.Value(data)})
	return rr
}

// wantCalls checks the order of what the router sent.
func (r *recordingResponder) wantCalls(t *testing.T, want ...string) {
	t.Helper()
	r.mu.Lock()
	defer r.mu.Unlock()
	if !slices.Equal(r.calls, want) {
		t.Fatalf("router sent %q, want %q", r.calls, want)
	}
}

// onlyEdit returns the single edit the router sent.
func (r *recordingResponder) onlyEdit(t *testing.T) discord.MessageRequest {
	t.Helper()
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.edits) != 1 {
		t.Fatalf("router sent %d edits, want 1", len(r.edits))
	}
	return r.edits[0]
}

// newTimers is an empty timer store whose timers never time out in a test.
func newTimers() *session.Store {
	return session.NewStore(session.IdleTimeout, nil)
}

// wantNewTimer checks that components are the buttons of a new timer in
// timers, and returns that timer: Start, Stop and Cancel, whose custom IDs
// name it.
func wantNewTimer(t *testing.T, components []discord.ComponentRequest, timers *session.Store) session.Timer {
	t.Helper()
	if len(components) != 1 {
		t.Fatalf("%d component rows, want 1", len(components))
	}
	row, ok := components[0].(discord.ActionRowRequest)
	if !ok || len(row.Components) != 3 {
		t.Fatalf("components = %+v, want one row of 3 buttons", components)
	}
	var labels []string
	var id string
	for i, c := range row.Components {
		b, ok := c.(discord.ButtonRequest)
		if !ok {
			t.Fatalf("component %d is %T, want a button", i, c)
		}
		labels = append(labels, b.Label)
		rest, ok := strings.CutPrefix(b.CustomID, "timer/")
		if !ok {
			t.Fatalf("custom ID %q, want a timer's", b.CustomID)
		}
		id, _, _ = strings.Cut(rest, "/")
	}
	if !slices.Equal(labels, []string{"Start", "Stop", "Cancel"}) {
		t.Errorf("buttons %q, want Start, Stop, Cancel", labels)
	}
	tm, ok := timers.Get(id)
	if !ok {
		t.Fatalf("no timer %q in the store", id)
	}
	if tm.State != session.Ready {
		t.Errorf("timer state %v, want Ready", tm.State)
	}
	return tm
}
