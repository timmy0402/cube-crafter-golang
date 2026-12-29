package command

import (
	"errors"
	"testing"

	"cubecrafter/app/adapter/discord"
	"cubecrafter/app/domain/solve"
	"cubecrafter/app/endpoints/embed"
	"cubecrafter/app/usecase"
)

func TestAdjustTimeDefinition(t *testing.T) {
	d := find(t, Deps{}, "adjust_time").Definition
	if o := optionNamed(t, d, "timeid"); o.Type != discord.OptionInteger || !o.Required {
		t.Errorf("timeid option: type %d, required %v; want a required integer", o.Type, o.Required)
	}
	o := optionNamed(t, d, "operation")
	if o.Type != discord.OptionString || !o.Required || len(o.Choices) != 2 {
		t.Fatalf("operation option = %+v, want a required string with two choices", o)
	}
	if o.Choices[0] != (discord.OptionChoiceRequest{Name: "+2 seconds", Value: "plus2"}) ||
		o.Choices[1] != (discord.OptionChoiceRequest{Name: "DNF", Value: "dnf"}) {
		t.Errorf("choices = %+v, want +2 seconds/plus2 and DNF/dnf", o.Choices)
	}
}

func TestAdjustTime(t *testing.T) {
	before := solve.Attempt{ID: 42, Raw: cs(1234)}
	tests := []struct {
		operation string
		after     solve.Attempt
		wantOp    usecase.AdjustOp
		want      string
	}{
		{"plus2", solve.Attempt{ID: 42, Raw: cs(1234), Penalty: solve.PenaltyPlus2}, usecase.AdjustPlus2,
			"Successfully adjusted time `42`: 12.34s -> 14.34s (+2)"},
		{"dnf", solve.Attempt{ID: 42, Raw: cs(1234), Penalty: solve.PenaltyDNF}, usecase.AdjustDNF,
			"Successfully adjusted time `42`: Marked as DNF"},
	}
	for _, tt := range tests {
		t.Run(tt.operation, func(t *testing.T) {
			uc := &fakeAdjustSolve{res: usecase.AdjustSolveResult{Before: before, After: tt.after}}
			msg := run(t, adjustTime(uc, nil), commandIn("adjust_time", intOpt("timeid", 42), strOpt("operation", tt.operation)))

			wantText(t, msg, tt.want, false)
			want := usecase.AdjustSolveInput{DiscordID: testUserID, Username: testUsername, TimeID: 42, Op: tt.wantOp}
			if uc.got != want {
				t.Errorf("use case got %+v, want %+v", uc.got, want)
			}
		})
	}
}

func TestAdjustTimeRefused(t *testing.T) {
	tests := []struct {
		err  error
		want string
	}{
		{usecase.ErrSolveNotFound, embed.TimeNotAccessible},
		{usecase.ErrNotYourSolve, embed.TimeNotAccessible},
		{solve.ErrAlreadyPlus2, embed.AlreadyPlus2},
		{solve.ErrPlus2OnDNF, embed.Plus2OnDNF},
	}
	for _, tt := range tests {
		t.Run(tt.err.Error(), func(t *testing.T) {
			uc := &fakeAdjustSolve{err: tt.err}
			msg := run(t, adjustTime(uc, nil), commandIn("adjust_time", intOpt("timeid", 42), strOpt("operation", "plus2")))
			wantText(t, msg, tt.want, true)
		})
	}
	// The two +2 refusals must read differently.
	if embed.AlreadyPlus2 == embed.Plus2OnDNF {
		t.Error("the two +2 refusals have the same text")
	}
}

func TestAdjustTimeErrors(t *testing.T) {
	c := adjustTime(&fakeAdjustSolve{err: errors.New("db down")}, nil)
	if _, err := c.Handler(t.Context(), commandIn("adjust_time", intOpt("timeid", 42), strOpt("operation", "dnf"))); err == nil {
		t.Error("use case error: handler returned nil, want the error")
	}
	uc := &fakeAdjustSolve{}
	if _, err := adjustTime(uc, nil).Handler(t.Context(), commandIn("adjust_time", intOpt("timeid", 42), strOpt("operation", "undo"))); err == nil || uc.calls != 0 {
		t.Errorf("unknown operation: err %v, %d calls; want an error and no call", err, uc.calls)
	}
}
