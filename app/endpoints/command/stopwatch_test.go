package command

import (
	"testing"

	"cubecrafter/app/adapter/discord"
	"cubecrafter/app/domain/puzzle"
	"cubecrafter/app/endpoints/embed"
)

func TestStopwatchDefinition(t *testing.T) {
	d := stopwatch(nil).Definition
	arg := optionNamed(t, d, "arg")
	if arg.Required || arg.Type != discord.OptionString || len(arg.Choices) != 11 {
		t.Errorf("arg option = required %v, type %d, %d choices; want an optional choice of all 11 puzzles", arg.Required, arg.Type, len(arg.Choices))
	}
}

// /stopwatch answers at once, publicly, with the prompt and a new timer's
// buttons.
func TestStopwatch(t *testing.T) {
	tests := []struct {
		name    string
		options string
		want    puzzle.Puzzle
	}{
		{"no puzzle chosen", `[]`, puzzle.Cube3},
		{"a puzzle chosen", `[{"name": "arg", "type": 3, "value": "4x4"}]`, puzzle.Cube4},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			timers := newTimers()
			rr := route(t, stopwatch(timers), tt.options)

			rr.wantCalls(t, "callback 4")
			cb := rr.callbacks[0]
			if cb.Data == nil || cb.Data.Content != embed.StopwatchPrompt || cb.Data.Flags&discord.MessageFlagEphemeral != 0 {
				t.Fatalf("reply = %+v, want the public prompt", cb.Data)
			}
			tm := wantNewTimer(t, cb.Data.Components, timers)
			if tm.OwnerID != testUserID || tm.Username != testUsername || tm.Puzzle != tt.want || tm.AppID != 200 || tm.Token != "tok" {
				t.Errorf("timer = %+v, want the user's %v timer with the command's token", tm, tt.want)
			}
		})
	}
}
