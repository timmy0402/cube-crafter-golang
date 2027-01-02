package command

import (
	"errors"
	"fmt"
	"testing"

	"cubecrafter/app/adapter/discord"
	"cubecrafter/app/endpoints/embed"
	"cubecrafter/app/usecase"
)

func TestDeleteTimeDefinition(t *testing.T) {
	o := optionNamed(t, find(t, Deps{}, "delete_time").Definition, "timeid")
	if o.Type != discord.OptionInteger || !o.Required {
		t.Errorf("timeid option: type %d, required %v; want a required integer", o.Type, o.Required)
	}
}

func TestDeleteTime(t *testing.T) {
	uc := &fakeDeleteSolve{}
	msg := run(t, deleteTime(uc, nil), commandIn("delete_time", intOpt("timeid", 42)))

	wantText(t, msg, "Successfully deleted record `42`.", false)
	want := usecase.DeleteSolveInput{DiscordID: testUserID, Username: testUsername, TimeID: 42}
	if uc.got != want {
		t.Errorf("use case got %+v, want %+v", uc.got, want)
	}
}

func TestDeleteTimeRefused(t *testing.T) {
	tests := []struct {
		err  error
		want string
	}{
		{usecase.ErrSolveNotFound, embed.TimeIDNotFound},
		{usecase.ErrNotYourSolve, embed.NotYourTime},
		{fmt.Errorf("wrapped: %w", usecase.ErrNotYourSolve), embed.NotYourTime},
	}
	for _, tt := range tests {
		t.Run(tt.err.Error(), func(t *testing.T) {
			msg := run(t, deleteTime(&fakeDeleteSolve{err: tt.err}, nil), commandIn("delete_time", intOpt("timeid", 42)))
			wantText(t, msg, tt.want, true)
		})
	}
}

func TestDeleteTimeErrors(t *testing.T) {
	c := deleteTime(&fakeDeleteSolve{err: errors.New("db down")}, nil)
	if _, err := c.Handler(t.Context(), commandIn("delete_time", intOpt("timeid", 42))); err == nil {
		t.Error("use case error: handler returned nil, want the error")
	}
	uc := &fakeDeleteSolve{}
	if _, err := deleteTime(uc, nil).Handler(t.Context(), commandIn("delete_time")); err == nil || uc.calls != 0 {
		t.Errorf("no timeid: err %v, %d calls; want an error and no call", err, uc.calls)
	}
}
