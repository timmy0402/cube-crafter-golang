package command

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"testing"

	"cubecrafter/app/adapter/discord"
	"cubecrafter/app/domain/puzzle"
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
