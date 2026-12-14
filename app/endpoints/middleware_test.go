package endpoints

import (
	"context"
	"errors"
	"testing"
	"time"

	"cubecrafter/app/adapter/discord"
)

// waitCommandLog returns the next command the fake logger received.
func waitCommandLog(t *testing.T, cl *fakeCommandLogger) commandLog {
	t.Helper()
	select {
	case got := <-cl.calls:
		return got
	case <-time.After(5 * time.Second):
		t.Fatal("no command was logged")
		return commandLog{}
	}
}

func TestLogCommands(t *testing.T) {
	tests := []struct {
		name string
		err  error
	}{
		{"logged", nil},
		{"a failed write still replies", errors.New("database down")},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cl := newFakeCommandLogger(tt.err)
			responder := &fakeResponder{}
			r := NewRouter(responder, discardLogger())
			r.Use(LogCommands(cl, discardLogger()))
			r.Command("reminder set", func(context.Context, *discord.Interaction) (*discord.InteractionCallbackRequest, error) {
				return contentReply("ok"), nil
			})

			r.HandleEvent(t.Context(), commandEvent(`{"id": "1", "name": "reminder", "type": 1, "options": [{"name": "set", "type": 1}]}`))

			if got := waitCommandLog(t, cl); got.name != "reminder_set" {
				t.Fatalf("logged %q, want the command and subcommand %q", got.name, "reminder_set")
			}
			if reply := responder.onlyReply(t).reply; reply.Data.Content != "ok" {
				t.Fatalf("reply = %+v, want the handler's", reply.Data)
			}
		})
	}
}

func TestLogCommandsOutlivesTheInteraction(t *testing.T) {
	cl := newFakeCommandLogger(nil)
	h := LogCommands(cl, discardLogger())(func(context.Context, *discord.Interaction) (*discord.InteractionCallbackRequest, error) {
		return contentReply("ok"), nil
	})
	ctx, cancel := context.WithCancel(t.Context())
	cancel() // the interaction is over before the write runs

	in := &discord.Interaction{Type: discord.InteractionApplicationCommand, Data: discord.CommandData{Name: "help"}}
	if _, err := h(ctx, in); err != nil {
		t.Fatal(err)
	}
	if got := waitCommandLog(t, cl); got.ctxErr != nil {
		t.Fatalf("write ran with a done context (%v), want it detached from the interaction", got.ctxErr)
	}
}

func TestLogCommandsSkipsNonCommands(t *testing.T) {
	cl := newFakeCommandLogger(nil)
	h := LogCommands(cl, discardLogger())(func(context.Context, *discord.Interaction) (*discord.InteractionCallbackRequest, error) {
		return contentReply("ok"), nil
	})

	if _, err := h(t.Context(), &discord.Interaction{Type: discord.InteractionComponent}); err != nil {
		t.Fatal(err)
	}
	select {
	case got := <-cl.calls:
		t.Fatalf("logged %+v for a component click, want nothing", got)
	case <-time.After(50 * time.Millisecond):
	}
}
