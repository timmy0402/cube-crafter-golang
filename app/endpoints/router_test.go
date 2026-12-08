package endpoints

import (
	"context"
	"errors"
	"slices"
	"testing"

	"cubecrafter/app/adapter/discord"
	"cubecrafter/app/adapter/discord/gateway"
	"cubecrafter/app/endpoints/embed"
)

func TestRouterRoutesCommands(t *testing.T) {
	tests := []struct {
		name string
		key  string
		data string
	}{
		{"by name", "help", `{"id": "1", "name": "help", "type": 1}`},
		{"by subcommand", "reminder set", `{"id": "1", "name": "reminder", "type": 1, "options": [
			{"name": "set", "type": 1, "options": [{"name": "time", "type": 3, "value": "07:30"}]}
		]}`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			responder := &fakeResponder{}
			r := NewRouter(responder, discardLogger())
			var got *discord.Interaction
			r.Command(tt.key, func(_ context.Context, in *discord.Interaction) (*discord.InteractionCallbackRequest, error) {
				got = in
				return contentReply("routed"), nil
			})
			r.Command("other", func(context.Context, *discord.Interaction) (*discord.InteractionCallbackRequest, error) {
				t.Error("routed to the wrong command")
				return contentReply("wrong"), nil
			})

			r.HandleEvent(t.Context(), commandEvent(tt.data))

			sent := responder.onlyReply(t)
			if sent.interactionID != 100 || sent.token != "tok" || sent.reply.Data.Content != "routed" {
				t.Fatalf("sent %+v, want the handler's reply to interaction 100 with token tok", sent)
			}
			if got == nil || got.User.ID != 500 || got.GuildID != 300 {
				t.Fatalf("handler got %+v, want user 500 in guild 300", got)
			}
		})
	}
}

func TestRouteKey(t *testing.T) {
	sub := func(name string, opts ...discord.CommandOption) discord.CommandOption {
		return discord.CommandOption{Name: name, Type: discord.OptionSubCommand, Options: opts}
	}
	tests := []struct {
		name string
		data discord.CommandData
		want string
	}{
		{"plain", discord.CommandData{Name: "help"}, "help"},
		{"option values are not part of the key", discord.CommandData{Name: "scramble", Options: []discord.CommandOption{
			{Name: "puzzle", Type: discord.OptionString, Value: []byte(`"3x3"`)},
		}}, "scramble"},
		{"subcommand", discord.CommandData{Name: "reminder", Options: []discord.CommandOption{sub("set")}}, "reminder set"},
		{"group and subcommand", discord.CommandData{Name: "a", Options: []discord.CommandOption{
			{Name: "b", Type: discord.OptionSubCommandGroup, Options: []discord.CommandOption{sub("c")}},
		}}, "a b c"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := routeKey(tt.data); got != tt.want {
				t.Fatalf("routeKey = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestRouterIgnoresWhatItCannotAnswer(t *testing.T) {
	tests := []struct {
		name string
		ev   gateway.Event
	}{
		{"another event", gateway.Event{Type: "GUILD_CREATE", Data: []byte(`{"id": "1"}`)}},
		{"undecodable interaction", gateway.Event{Type: "INTERACTION_CREATE", Data: []byte(`{"id":`)}},
		{"component click", interactionEvent(discord.InteractionComponent, `{"custom_id": "timer/1/stop", "component_type": 2}`)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			responder := &fakeResponder{}
			r := NewRouter(responder, discardLogger())
			r.Command("help", func(context.Context, *discord.Interaction) (*discord.InteractionCallbackRequest, error) {
				t.Error("handler ran")
				return contentReply("help"), nil
			})

			r.HandleEvent(t.Context(), tt.ev)

			if sent := responder.sent(); len(sent) != 0 {
				t.Fatalf("router sent %+v, want nothing", sent)
			}
		})
	}
}

func TestRouterRepliesWithErrorWhenItCannotRunTheCommand(t *testing.T) {
	tests := []struct {
		name        string
		handler     Handler
		wantContent string
	}{
		{"unknown command", nil, embed.UnknownCommand},
		{"handler error", func(context.Context, *discord.Interaction) (*discord.InteractionCallbackRequest, error) {
			return nil, errors.New("database down")
		}, embed.CommandFailed},
		{"handler panic", func(context.Context, *discord.Interaction) (*discord.InteractionCallbackRequest, error) {
			panic("boom")
		}, embed.CommandFailed},
		{"no reply and no error", func(context.Context, *discord.Interaction) (*discord.InteractionCallbackRequest, error) {
			return nil, nil
		}, embed.CommandFailed},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			responder := &fakeResponder{}
			r := NewRouter(responder, discardLogger())
			if tt.handler != nil {
				r.Command("help", tt.handler)
			}

			r.HandleEvent(t.Context(), commandEvent(`{"id": "1", "name": "help", "type": 1}`))

			reply := responder.onlyReply(t).reply
			if reply.Type != discord.CallbackChannelMessage || reply.Data == nil ||
				reply.Data.Content != tt.wantContent || reply.Data.Flags&discord.MessageFlagEphemeral == 0 {
				t.Fatalf("reply = %+v (data %+v), want an ephemeral %q", reply, reply.Data, tt.wantContent)
			}
		})
	}
}

func TestRouterMiddlewareOrder(t *testing.T) {
	var order []string
	trace := func(name string) Middleware {
		return func(next Handler) Handler {
			return func(ctx context.Context, in *discord.Interaction) (*discord.InteractionCallbackRequest, error) {
				order = append(order, name+" before")
				reply, err := next(ctx, in)
				order = append(order, name+" after")
				return reply, err
			}
		}
	}
	r := NewRouter(&fakeResponder{}, discardLogger())
	r.Command("help", func(context.Context, *discord.Interaction) (*discord.InteractionCallbackRequest, error) {
		order = append(order, "handler")
		return contentReply("help"), nil
	})
	r.Use(trace("first"), trace("second"))

	r.HandleEvent(t.Context(), commandEvent(`{"id": "1", "name": "help", "type": 1}`))

	want := []string{"first before", "second before", "handler", "second after", "first after"}
	if !slices.Equal(order, want) {
		t.Fatalf("order = %q, want %q", order, want)
	}
}

func TestRouterCommandRegisteredTwicePanics(t *testing.T) {
	r := NewRouter(&fakeResponder{}, discardLogger())
	h := func(context.Context, *discord.Interaction) (*discord.InteractionCallbackRequest, error) {
		return nil, nil
	}
	r.Command("help", h)
	defer func() {
		if recover() == nil {
			t.Fatal("second Command(\"help\") did not panic")
		}
	}()
	r.Command("help", h)
}
