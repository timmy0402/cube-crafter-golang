package command

import (
	"errors"
	"testing"
	"time"

	"cubecrafter/app/adapter/discord"
	"cubecrafter/app/domain/puzzle"
	"cubecrafter/app/domain/solve"
	"cubecrafter/app/endpoints/embed"
	"cubecrafter/app/usecase"
)

func cs(n int64) time.Duration { return time.Duration(n) * solve.Centisecond }

func TestTimeDefinition(t *testing.T) {
	o := optionNamed(t, find(t, Deps{}, "time").Definition, "puzzle")
	if o.Type != discord.OptionString || o.Required {
		t.Errorf("puzzle option: type %d, required %v; want an optional string", o.Type, o.Required)
	}
	if len(o.Choices) != 14 {
		t.Fatalf("%d puzzle choices, want 14", len(o.Choices))
	}
	if c := o.Choices[0]; c.Name != "2x2" || c.Value != "2x2" {
		t.Errorf("first choice = %+v, want 2x2", c)
	}
	if c := o.Choices[6]; c.Name != "pyraminx" || c.Value != "PYRA" {
		t.Errorf("seventh choice = %+v, want pyraminx with the stored key PYRA", c)
	}
	if c := o.Choices[12]; c.Name != "3x3 one-handed" || c.Value != "3x3OH" {
		t.Errorf("thirteenth choice = %+v, want 3x3 one-handed with the stored key 3x3OH", c)
	}
}

func TestTimePuzzle(t *testing.T) {
	tests := []struct {
		name string
		in   *discord.Interaction
		want puzzle.Puzzle
	}{
		{"left out: 3x3", commandIn("time"), puzzle.Cube3},
		{"chosen", commandIn("time", strOpt("puzzle", "PYRA")), puzzle.Pyraminx},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			uc := &fakeSolveHistory{}
			run(t, solveTimes(uc), tt.in)
			if uc.gotPuzzle != tt.want || uc.gotUser != testUserID {
				t.Errorf("use case got user %d, puzzle %v; want %d, %v", uc.gotUser, uc.gotPuzzle, testUserID, tt.want)
			}
		})
	}
}

func TestTimeNothingToShow(t *testing.T) {
	msg := run(t, solveTimes(&fakeSolveHistory{}), commandIn("time"))
	wantText(t, msg, embed.NoSolvesYet, true)

	msg = run(t, solveTimes(&fakeSolveHistory{res: usecase.SolveHistoryResult{Registered: true}}), commandIn("time"))
	wantText(t, msg, "No solve history found for **3x3**.", true)
}

func TestTimeEmbed(t *testing.T) {
	uc := &fakeSolveHistory{res: usecase.SolveHistoryResult{
		Registered: true,
		Attempts: []solve.Attempt{
			{ID: 7, Raw: cs(1234), Penalty: solve.PenaltyPlus2},
			{ID: 6, Raw: cs(1200)},
			{ID: 3, Raw: cs(1500), Penalty: solve.PenaltyDNF},
		},
		Ao5: &solve.Mean{DNF: true},
	}}
	e := wantEmbed(t, run(t, solveTimes(uc), commandIn("time")))

	if e.Title != "cuber's 3x3 Solve Times" || e.Color != embed.ColorBlue {
		t.Errorf("embed = %q color %#x, want \"cuber's 3x3 Solve Times\" in blue", e.Title, e.Color)
	}
	want := []discord.EmbedFieldRequest{
		{Name: "ID", Value: "7\n6\n3", Inline: true},
		{Name: "Time", Value: "14.34s (+2)\n12.00s\n15.00s (DNF)", Inline: true},
		{Name: "Stats", Value: "**Ao5:** DNF\n**Ao12:** N/A", Inline: true},
	}
	if len(e.Fields) != len(want) {
		t.Fatalf("%d fields, want %d", len(e.Fields), len(want))
	}
	for i := range want {
		if e.Fields[i] != want[i] {
			t.Errorf("field %d = %+v, want %+v", i, e.Fields[i], want[i])
		}
	}
}

func TestTimeErrors(t *testing.T) {
	c := solveTimes(&fakeSolveHistory{err: errors.New("db down")})
	if _, err := c.Handler(t.Context(), commandIn("time")); err == nil {
		t.Error("use case error: handler returned nil, want the error")
	}
	c = solveTimes(&fakeSolveHistory{})
	if _, err := c.Handler(t.Context(), commandIn("time", strOpt("puzzle", "8x8"))); err == nil {
		t.Error("unknown puzzle: handler returned nil, want an error")
	}
}
