package endpoints

import (
	"context"
	"errors"
	"fmt"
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

// deferredHandler calls Defer, then answers with reply and err.
func deferredHandler(t *testing.T, reply *discord.InteractionCallbackRequest, err error) Handler {
	return func(ctx context.Context, _ *discord.Interaction) (*discord.InteractionCallbackRequest, error) {
		if derr := Defer(ctx); derr != nil {
			t.Errorf("Defer = %v, want nil", derr)
		}
		return reply, err
	}
}

// A handler that defers gets a type-5 callback at once, and its reply then
// replaces the "thinking…", through the application's webhook.
func TestRouterDefer(t *testing.T) {
	responder := &fakeResponder{}
	r := NewRouter(responder, discardLogger())
	r.Command("scramble", func(ctx context.Context, _ *discord.Interaction) (*discord.InteractionCallbackRequest, error) {
		if got := responder.order(); len(got) != 0 {
			t.Errorf("before Defer the router sent %q, want nothing", got)
		}
		if err := Defer(ctx); err != nil {
			t.Fatal(err)
		}
		if got := responder.order(); !slices.Equal(got, []string{"callback 5"}) {
			t.Errorf("after Defer the router sent %q, want the deferral", got)
		}
		return contentReply("R U R' U'"), nil
	})

	r.HandleEvent(t.Context(), commandEvent(`{"id": "1", "name": "scramble", "type": 1}`))

	if got := responder.order(); !slices.Equal(got, []string{"callback 5", "edit"}) {
		t.Fatalf("calls = %q, want the deferral then an edit", got)
	}
	deferral := responder.onlyReply(t)
	if deferral.interactionID != 100 || deferral.token != "tok" || deferral.reply.Data != nil {
		t.Errorf("deferral = %+v, want a bare type 5 to interaction 100", deferral)
	}
	edit := responder.onlyEdit(t)
	if edit.appID != 200 || edit.token != "tok" || edit.msg.Content != "R U R' U'" {
		t.Errorf("edit = %+v, want the handler's reply through application 200's webhook", edit)
	}
}

func TestRouterDeferTwiceSendsOneCallback(t *testing.T) {
	responder := &fakeResponder{}
	r := NewRouter(responder, discardLogger())
	r.Command("scramble", func(ctx context.Context, _ *discord.Interaction) (*discord.InteractionCallbackRequest, error) {
		_ = Defer(ctx)
		_ = Defer(ctx)
		return contentReply("done"), nil
	})

	r.HandleEvent(t.Context(), commandEvent(`{"id": "1", "name": "scramble", "type": 1}`))

	if got := responder.order(); !slices.Equal(got, []string{"callback 5", "edit"}) {
		t.Fatalf("calls = %q, want one deferral then an edit", got)
	}
}

// After a deferral, the router's error reply is an edit, and public: Discord
// keeps the visibility the deferral set.
func TestRouterDeferThenFail(t *testing.T) {
	tests := []struct {
		name    string
		handler func(t *testing.T) Handler
	}{
		{"error", func(t *testing.T) Handler { return deferredHandler(t, nil, errors.New("scrambler down")) }},
		{"no reply", func(t *testing.T) Handler { return deferredHandler(t, nil, nil) }},
		{"reply without a message", func(t *testing.T) Handler {
			return deferredHandler(t, &discord.InteractionCallbackRequest{Type: discord.CallbackChannelMessage}, nil)
		}},
		{"panic", func(t *testing.T) Handler {
			return func(ctx context.Context, _ *discord.Interaction) (*discord.InteractionCallbackRequest, error) {
				_ = Defer(ctx)
				panic("boom")
			}
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			responder := &fakeResponder{}
			r := NewRouter(responder, discardLogger())
			r.Command("scramble", tt.handler(t))

			r.HandleEvent(t.Context(), commandEvent(`{"id": "1", "name": "scramble", "type": 1}`))

			if got := responder.order(); !slices.Equal(got, []string{"callback 5", "edit"}) {
				t.Fatalf("calls = %q, want the deferral then an edit", got)
			}
			msg := responder.onlyEdit(t).msg
			if msg.Content != embed.CommandFailed || msg.Flags != 0 {
				t.Errorf("edit = %+v, want %q with no flags", msg, embed.CommandFailed)
			}
		})
	}
}

// An edit can't make a reply ephemeral, so the flag is dropped rather than
// sent to Discord.
func TestRouterDeferThenEphemeralReply(t *testing.T) {
	responder := &fakeResponder{}
	r := NewRouter(responder, discardLogger())
	r.Command("scramble", deferredHandler(t, ephemeral("only for you"), nil))

	r.HandleEvent(t.Context(), commandEvent(`{"id": "1", "name": "scramble", "type": 1}`))

	msg := responder.onlyEdit(t).msg
	if msg.Content != "only for you" || msg.Flags&discord.MessageFlagEphemeral != 0 {
		t.Errorf("edit = %+v, want the reply without the ephemeral flag", msg)
	}
}

// If the deferral fails, the token is most likely spent, so nothing more is
// sent.
func TestRouterDeferFails(t *testing.T) {
	responder := &fakeResponder{err: errors.New("unknown interaction")}
	r := NewRouter(responder, discardLogger())
	var deferErr error
	r.Command("scramble", func(ctx context.Context, _ *discord.Interaction) (*discord.InteractionCallbackRequest, error) {
		deferErr = Defer(ctx)
		return contentReply("done"), nil
	})

	r.HandleEvent(t.Context(), commandEvent(`{"id": "1", "name": "scramble", "type": 1}`))

	if deferErr == nil {
		t.Error("Defer = nil, want the callback's error")
	}
	if got := responder.order(); !slices.Equal(got, []string{"callback 5"}) {
		t.Fatalf("calls = %q, want only the failed deferral", got)
	}
}

// Outside a handler the router runs, Defer does nothing.
func TestDeferOutsideRouter(t *testing.T) {
	if err := Defer(t.Context()); err != nil {
		t.Errorf("Defer = %v, want nil", err)
	}
}

// A handler that answers in time without deferring still gets a plain
// callback, and no edit.
func TestRouterWithoutDeferSendsNoEdit(t *testing.T) {
	responder := &fakeResponder{}
	r := NewRouter(responder, discardLogger())
	r.Command("help", func(context.Context, *discord.Interaction) (*discord.InteractionCallbackRequest, error) {
		return contentReply("help"), nil
	})

	r.HandleEvent(t.Context(), commandEvent(`{"id": "1", "name": "help", "type": 1}`))

	if got := responder.order(); !slices.Equal(got, []string{"callback 4"}) {
		t.Fatalf("calls = %q, want one type-4 callback", got)
	}
}

// An error that comes with a reply is logged, and the handler's reply is sent
// instead of the generic one, deferred or not.
func TestRouterErrorWithReply(t *testing.T) {
	for _, deferred := range []bool{false, true} {
		t.Run(fmt.Sprintf("deferred=%v", deferred), func(t *testing.T) {
			responder := &fakeResponder{}
			r := NewRouter(responder, discardLogger())
			r.Command("scramble", func(ctx context.Context, _ *discord.Interaction) (*discord.InteractionCallbackRequest, error) {
				if deferred {
					_ = Defer(ctx)
				}
				return contentReply("Failed to retrieve scramble."), errors.New("scrambler: 503")
			})

			r.HandleEvent(t.Context(), commandEvent(`{"id": "1", "name": "scramble", "type": 1}`))

			var got string
			if deferred {
				got = responder.onlyEdit(t).msg.Content
			} else {
				got = responder.onlyReply(t).reply.Data.Content
			}
			if got != "Failed to retrieve scramble." {
				t.Errorf("sent %q, want the handler's reply", got)
			}
		})
	}
}
