package command

import (
	"errors"
	"fmt"
	"slices"
	"testing"

	"cubecrafter/app/adapter/discord"
	"cubecrafter/app/domain/puzzle"
	"cubecrafter/app/endpoints/embed"
	"cubecrafter/app/usecase"
)

func TestSolveDefinition(t *testing.T) {
	d := solveScramble(&fakeSolveScramble{}).Definition

	p := optionNamed(t, d, "puzzle")
	var keys []any
	for _, c := range p.Choices {
		keys = append(keys, c.Value)
	}
	if !p.Required || !slices.Equal(keys, []any{"2x2", "3x3", "PYRA", "SKEWB"}) {
		t.Errorf("puzzle option = required %v, choices %v, want required with the four puzzles that have a solver", p.Required, keys)
	}

	s := optionNamed(t, d, "scramble")
	if s.Type != discord.OptionString || !s.Required || s.MaxLength != 1000 {
		t.Errorf("scramble option = %+v, want a required string of at most 1000 characters", s)
	}
}

// wantPrivateEdit checks that the router sent a private deferral and then one
// edit, which Discord shows to the user alone, and returns the edit.
func wantPrivateEdit(t *testing.T, rr *recordingResponder) discord.MessageRequest {
	t.Helper()
	rr.wantCalls(t, "callback 5", "edit")
	if data := rr.callbacks[0].Data; data == nil || data.Flags != discord.MessageFlagEphemeral {
		t.Errorf("deferral's data = %+v, want the ephemeral flag", data)
	}
	return rr.onlyEdit(t)
}

// The embed shows the scramble as it was solved, not as it was typed.
func TestSolve(t *testing.T) {
	uc := &fakeSolveScramble{res: usecase.SolveScrambleResult{Scramble: "F R U R'", Solution: "R U' R' F'"}}
	rr := route(t, solveScramble(uc), `[{"name": "puzzle", "type": 3, "value": "PYRA"}, {"name": "scramble", "type": 3, "value": "F R U R’"}]`)

	msg := wantPrivateEdit(t, rr)
	e := wantEmbed(t, &msg)
	want := embed.Solution(puzzle.Pyraminx, "F R U R'", "R U' R' F'")
	if e.Title != want.Title || e.Description != want.Description {
		t.Errorf("embed = %+v, want %+v", e, want)
	}
	if uc.gotPuzzle != puzzle.Pyraminx || uc.gotScramble != "F R U R’" {
		t.Errorf("asked for %v, %q; want PYRA and the scramble as typed", uc.gotPuzzle, uc.gotScramble)
	}
}

// A refused scramble shows the Scrambler's reason, and an outage says so. Both
// stay private, as does the router's own reply to any other error.
func TestSolveErrors(t *testing.T) {
	const detail = "Not a valid 3x3x3 Cube scramble: move 3, Q, is unknown or can't be done there"
	tests := []struct {
		name string
		err  error
		want string
	}{
		{"refused moves", &usecase.MovesError{Detail: detail}, detail},
		{"the Scrambler down", fmt.Errorf("scrambler: 503: %w", usecase.ErrScramblerUnavailable), embed.SolutionFailed},
		{"another error", errors.New("something else"), embed.CommandFailed},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rr := route(t, solveScramble(&fakeSolveScramble{err: tt.err}), `[{"name": "puzzle", "type": 3, "value": "3x3"}, {"name": "scramble", "type": 3, "value": "R U Q"}]`)
			msg := wantPrivateEdit(t, rr)
			wantText(t, &msg, tt.want, false)
		})
	}
}
