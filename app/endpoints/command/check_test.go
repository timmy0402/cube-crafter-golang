package command

import (
	"errors"
	"fmt"
	"testing"

	"cubecrafter/app/adapter/discord"
	"cubecrafter/app/domain/puzzle"
	"cubecrafter/app/endpoints/embed"
	"cubecrafter/app/usecase"
)

// checkOptionsJSON are /check's options as Discord sends them.
const checkOptionsJSON = `[
	{"name": "puzzle", "type": 3, "value": "PYRA"},
	{"name": "scramble", "type": 3, "value": "R U’ l"},
	{"name": "solution", "type": 3, "value": "l' U R'"}
]`

func TestCheckDefinition(t *testing.T) {
	d := check(&fakeCheckSolution{}).Definition

	if p := optionNamed(t, d, "puzzle"); !p.Required || len(p.Choices) != len(puzzle.All()) {
		t.Errorf("puzzle option = required %v with %d choices, want required with all %d puzzles", p.Required, len(p.Choices), len(puzzle.All()))
	}
	for name, limit := range map[string]int{"scramble": 1000, "solution": 5000} {
		if o := optionNamed(t, d, name); o.Type != discord.OptionString || !o.Required || o.MaxLength != limit {
			t.Errorf("%s option = %+v, want a required string of at most %d characters", name, o, limit)
		}
	}
}

// wantPrivateDeferral checks that the router deferred privately, then edited
// the answer in, and returns that answer. Discord keeps it private.
func wantPrivateDeferral(t *testing.T, rr *recordingResponder) *discord.MessageRequest {
	t.Helper()
	rr.wantCalls(t, "callback 5", "edit")
	if data := rr.callbacks[0].Data; data == nil || data.Flags != discord.MessageFlagEphemeral {
		t.Errorf("deferral's data = %+v, want the ephemeral flag", data)
	}
	msg := rr.onlyEdit(t)
	return &msg
}

func TestCheck(t *testing.T) {
	tests := []struct {
		solved      bool
		title       string
		description string
		color       int
	}{
		{true, "Solved", "Your solution solves this pyraminx scramble:\n\nR U’ l", embed.ColorGreen},
		{false, "Not Solved", "Your solution doesn't solve this pyraminx scramble:\n\nR U’ l", embed.ColorRed},
	}
	for _, tt := range tests {
		t.Run(tt.title, func(t *testing.T) {
			uc := &fakeCheckSolution{solved: tt.solved}
			e := wantEmbed(t, wantPrivateDeferral(t, route(t, check(uc), checkOptionsJSON)))
			if e.Title != tt.title || e.Description != tt.description || e.Color != tt.color {
				t.Errorf("embed = %+v, want %q, %q in %#x", e, tt.title, tt.description, tt.color)
			}
			want := usecase.CheckSolutionInput{Puzzle: puzzle.Pyraminx, Scramble: "R U’ l", Solution: "l' U R'"}
			if uc.got != want {
				t.Errorf("checked %+v, want %+v", uc.got, want)
			}
		})
	}
}

// Every failure after the deferral is private too, with its own words.
func TestCheckFailures(t *testing.T) {
	const reason = "Not a valid Pyraminx solution: move 2, Q, is unknown or can't be done there"
	tests := []struct {
		name string
		err  error
		want string
	}{
		{"moves refused", &usecase.MovesError{Detail: reason}, reason},
		{"the Scrambler down", fmt.Errorf("scrambler: 503: %w", usecase.ErrScramblerUnavailable), embed.CheckFailed},
		{"something else", errors.New("something else"), embed.CommandFailed},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rr := route(t, check(&fakeCheckSolution{err: tt.err}), checkOptionsJSON)
			// An edit carries no flag: the deferral has made it private.
			wantText(t, wantPrivateDeferral(t, rr), tt.want, false)
		})
	}
}

// A refusal of the user's moves is an answer, not a failure to log. An outage
// is logged, so its error comes with the reply.
func TestCheckErrorsForTheLog(t *testing.T) {
	in := commandIn("check", strOpt("puzzle", "3x3"), strOpt("scramble", "R"), strOpt("solution", "Q"))

	if _, err := check(&fakeCheckSolution{err: &usecase.MovesError{Detail: "no"}}).Handler(t.Context(), in); err != nil {
		t.Errorf("refused moves: err = %v, want nil", err)
	}
	down := fmt.Errorf("scrambler: 503: %w", usecase.ErrScramblerUnavailable)
	if _, err := check(&fakeCheckSolution{err: down}).Handler(t.Context(), in); !errors.Is(err, usecase.ErrScramblerUnavailable) {
		t.Errorf("the Scrambler down: err = %v, want ErrScramblerUnavailable", err)
	}
}

// Discord never leaves out a required option, so a missing one fails before the
// deferral, and nothing is checked.
func TestCheckMissingOption(t *testing.T) {
	uc := &fakeCheckSolution{}
	rr := route(t, check(uc), `[{"name": "puzzle", "type": 3, "value": "3x3"}, {"name": "scramble", "type": 3, "value": "R"}]`)

	rr.wantCalls(t, "callback 4")
	wantText(t, rr.callbacks[0].Data, embed.CommandFailed, true)
	if uc.calls != 0 {
		t.Errorf("the use case ran %d times, want 0", uc.calls)
	}
}
