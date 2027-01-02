package endpoints

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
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
		{"autocomplete", interactionEvent(discord.InteractionAutocomplete, `{"id": "1", "name": "help", "type": 1}`)},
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

// Only a GUILD_CREATE the gateway marked Joined reaches the OnGuildJoin
// handler, decoded.
func TestRouterOnGuildJoin(t *testing.T) {
	tests := []struct {
		name     string
		ev       gateway.Event
		wantCall bool
	}{
		{"joined", gateway.Event{Type: "GUILD_CREATE", Joined: true, Data: []byte(`{"id": "7", "name": "Cube Club"}`)}, true},
		{"filled in, not joined", gateway.Event{Type: "GUILD_CREATE", Data: []byte(`{"id": "7"}`)}, false},
		{"undecodable", gateway.Event{Type: "GUILD_CREATE", Joined: true, Data: []byte(`{"id":`)}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := NewRouter(&fakeResponder{}, discardLogger())
			var got []discord.GuildCreate
			r.OnGuildJoin(func(ctx context.Context, g discord.GuildCreate) {
				if _, ok := ctx.Deadline(); !ok {
					t.Error("handler context has no deadline")
				}
				got = append(got, g)
			})

			r.HandleEvent(t.Context(), tt.ev)

			if tt.wantCall != (len(got) == 1) {
				t.Fatalf("handler got %+v, want called %v", got, tt.wantCall)
			}
			if tt.wantCall && (got[0].ID != 7 || got[0].Name != "Cube Club") {
				t.Fatalf("handler got %+v, want guild 7 Cube Club", got[0])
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

// DeferPrivate sends a type 5 only the user sees. Discord keeps that for every
// reply after it, so each one goes out as a plain edit and none is logged as
// shown to everyone.
func TestRouterDeferPrivate(t *testing.T) {
	tests := []struct {
		name  string
		reply *discord.InteractionCallbackRequest
		err   error
		want  string
	}{
		{"a reply", contentReply("F U2 R'"), nil, "F U2 R'"},
		{"an ephemeral reply", ephemeral("only for you"), nil, "only for you"},
		{"an error", nil, errors.New("scrambler down"), embed.CommandFailed},
		{"an error with a reply", contentReply("try later"), errors.New("scrambler down"), "try later"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			responder := &fakeResponder{}
			var logged strings.Builder
			r := NewRouter(responder, slog.New(slog.NewTextHandler(&logged, nil)))
			r.Command("solve", func(ctx context.Context, _ *discord.Interaction) (*discord.InteractionCallbackRequest, error) {
				if err := DeferPrivate(ctx); err != nil {
					t.Errorf("DeferPrivate = %v, want nil", err)
				}
				return tt.reply, tt.err
			})

			r.HandleEvent(t.Context(), commandEvent(`{"id": "1", "name": "solve", "type": 1}`))

			if got := responder.order(); !slices.Equal(got, []string{"callback 5", "edit"}) {
				t.Fatalf("calls = %q, want the deferral then an edit", got)
			}
			if data := responder.onlyReply(t).reply.Data; data == nil || data.Flags != discord.MessageFlagEphemeral {
				t.Errorf("deferral's data = %+v, want only the ephemeral flag", data)
			}
			if msg := responder.onlyEdit(t).msg; msg.Content != tt.want || msg.Flags != 0 {
				t.Errorf("edit = %+v, want %q with no flags", msg, tt.want)
			}
			if strings.Contains(logged.String(), "shown to everyone") {
				t.Errorf("logged %q, want no warning that a private reply is public", logged.String())
			}
		})
	}
}

// The first deferral decides who sees the reply.
func TestRouterDeferPrivateAfterDefer(t *testing.T) {
	responder := &fakeResponder{}
	r := NewRouter(responder, discardLogger())
	r.Command("solve", func(ctx context.Context, _ *discord.Interaction) (*discord.InteractionCallbackRequest, error) {
		_ = Defer(ctx)
		_ = DeferPrivate(ctx)
		return contentReply("done"), nil
	})

	r.HandleEvent(t.Context(), commandEvent(`{"id": "1", "name": "solve", "type": 1}`))

	if got := responder.order(); !slices.Equal(got, []string{"callback 5", "edit"}) {
		t.Fatalf("calls = %q, want one deferral then an edit", got)
	}
	if data := responder.onlyReply(t).reply.Data; data != nil {
		t.Errorf("deferral's data = %+v, want none: it is public", data)
	}
}

// Outside a handler the router runs, Defer and DeferPrivate do nothing.
func TestDeferOutsideRouter(t *testing.T) {
	if err := Defer(t.Context()); err != nil {
		t.Errorf("Defer = %v, want nil", err)
	}
	if err := DeferPrivate(t.Context()); err != nil {
		t.Errorf("DeferPrivate = %v, want nil", err)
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

// A component is routed by its custom ID, and the handler reads the parts of
// the ID its pattern names.
func TestRouterRoutesComponents(t *testing.T) {
	responder := &fakeResponder{}
	r := NewRouter(responder, discardLogger())
	var gotID, gotTZ string
	r.Component("timer/{id}/stop", func(ctx context.Context, in *discord.Interaction) (*discord.InteractionCallbackRequest, error) {
		gotID = PathValue(ctx, "id")
		return &discord.InteractionCallbackRequest{Type: discord.CallbackUpdateMessage, Data: &discord.MessageRequest{Content: "stopped"}}, nil
	})
	r.Component("reminder/time/{tz...}", func(ctx context.Context, in *discord.Interaction) (*discord.InteractionCallbackRequest, error) {
		gotTZ = PathValue(ctx, "tz")
		return ephemeral("saved"), nil
	})

	r.HandleEvent(t.Context(), componentEvent("timer/0a1b/stop"))
	r.HandleEvent(t.Context(), interactionEvent(discord.InteractionModalSubmit,
		`{"custom_id": "reminder/time/America/New_York", "components": []}`))

	if gotID != "0a1b" || gotTZ != "America/New_York" {
		t.Errorf("PathValue gave id %q and tz %q, want 0a1b and America/New_York", gotID, gotTZ)
	}
	sent := responder.sent()
	if len(sent) != 2 || sent[0].reply.Type != discord.CallbackUpdateMessage || sent[0].reply.Data.Content != "stopped" ||
		sent[1].reply.Data.Content != "saved" {
		t.Fatalf("sent %+v, want the update then the modal's reply", sent)
	}
}

// When two patterns match, the first registered wins.
func TestRouterComponentFirstMatchWins(t *testing.T) {
	responder := &fakeResponder{}
	r := NewRouter(responder, discardLogger())
	r.Component("timer/{id}/stop", func(context.Context, *discord.Interaction) (*discord.InteractionCallbackRequest, error) {
		return contentReply("first"), nil
	})
	r.Component("timer/{id}/{action}", func(context.Context, *discord.Interaction) (*discord.InteractionCallbackRequest, error) {
		return contentReply("second"), nil
	})

	r.HandleEvent(t.Context(), componentEvent("timer/0a1b/stop"))

	if got := responder.onlyReply(t).reply.Data.Content; got != "first" {
		t.Fatalf("reply = %q, want the first route's", got)
	}
}

// A button the bot has no route for, such as one from an older version, gets
// an ephemeral answer instead of Discord's "This interaction failed".
func TestRouterUnknownComponent(t *testing.T) {
	responder := &fakeResponder{}
	r := NewRouter(responder, discardLogger())
	r.Component("timer/{id}/stop", func(context.Context, *discord.Interaction) (*discord.InteractionCallbackRequest, error) {
		t.Error("handler ran")
		return contentReply("stopped"), nil
	})

	r.HandleEvent(t.Context(), componentEvent("timer/0a1b/start"))

	reply := responder.onlyReply(t).reply
	if reply.Type != discord.CallbackChannelMessage || reply.Data.Content != embed.UnknownComponent ||
		reply.Data.Flags&discord.MessageFlagEphemeral == 0 {
		t.Fatalf("reply = %+v (data %+v), want an ephemeral %q", reply, reply.Data, embed.UnknownComponent)
	}
}

func TestRouterComponentPanics(t *testing.T) {
	h := func(context.Context, *discord.Interaction) (*discord.InteractionCallbackRequest, error) {
		return nil, nil
	}
	tests := []struct {
		name     string
		patterns []string
	}{
		{"malformed", []string{"timer/{id"}},
		{"twice", []string{"timer/{id}/stop", "timer/{id}/stop"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := NewRouter(&fakeResponder{}, discardLogger())
			defer func() {
				if recover() == nil {
					t.Fatalf("registering %q did not panic", tt.patterns)
				}
			}()
			for _, p := range tt.patterns {
				r.Component(p, h)
			}
		})
	}
}

// A component's deferral is a type 6, which shows nothing, and the reply then
// edits the component's message. A modal submit has no message of its own, so
// its deferral is a type 5, like a command's.
func TestRouterComponentDefer(t *testing.T) {
	tests := []struct {
		name string
		ev   gateway.Event
		want string
	}{
		{"button", componentEvent("timer/0a1b/confirm"), "callback 6"},
		{"modal submit", interactionEvent(discord.InteractionModalSubmit, `{"custom_id": "timer/0a1b/confirm", "components": []}`), "callback 5"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			responder := &fakeResponder{}
			r := NewRouter(responder, discardLogger())
			r.Component("timer/{id}/confirm", deferredHandler(t, &discord.InteractionCallbackRequest{
				Type: discord.CallbackUpdateMessage,
				Data: &discord.MessageRequest{Content: "Solve Completed!"},
			}, nil))

			r.HandleEvent(t.Context(), tt.ev)

			if got := responder.order(); !slices.Equal(got, []string{tt.want, "edit"}) {
				t.Fatalf("calls = %q, want %q then an edit", got, tt.want)
			}
			if edit := responder.onlyEdit(t); edit.appID != 200 || edit.token != "tok" || edit.msg.Content != "Solve Completed!" {
				t.Errorf("edit = %+v, want the handler's reply through application 200's webhook", edit)
			}
		})
	}
}

// A bare type 6 acknowledges a click and changes nothing: sent as the callback,
// or, after a deferral, not sent again.
func TestRouterBareAcknowledgement(t *testing.T) {
	ack := &discord.InteractionCallbackRequest{Type: discord.CallbackDeferredUpdateMessage}
	for _, deferred := range []bool{false, true} {
		t.Run(fmt.Sprintf("deferred=%v", deferred), func(t *testing.T) {
			responder := &fakeResponder{}
			r := NewRouter(responder, discardLogger())
			r.Component("timer/{id}/start", func(ctx context.Context, _ *discord.Interaction) (*discord.InteractionCallbackRequest, error) {
				if deferred {
					_ = Defer(ctx)
				}
				return ack, nil
			})

			r.HandleEvent(t.Context(), componentEvent("timer/0a1b/start"))

			if got := responder.order(); !slices.Equal(got, []string{"callback 6"}) {
				t.Fatalf("calls = %q, want one type-6 callback", got)
			}
		})
	}
}

// A modal is sent as a type 9 callback. After a deferral it can't be, so the
// router replaces it with its error reply.
func TestRouterModal(t *testing.T) {
	modal := &discord.InteractionCallbackRequest{Type: discord.CallbackModal, Modal: &discord.ModalRequest{CustomID: "reminder/custom", Title: "Daily Reminder"}}
	t.Run("sent", func(t *testing.T) {
		responder := &fakeResponder{}
		r := NewRouter(responder, discardLogger())
		r.Component("reminder/tz", func(context.Context, *discord.Interaction) (*discord.InteractionCallbackRequest, error) {
			return modal, nil
		})

		r.HandleEvent(t.Context(), componentEvent("reminder/tz"))

		if reply := responder.onlyReply(t).reply; reply.Type != discord.CallbackModal || reply.Modal != modal.Modal {
			t.Fatalf("reply = %+v, want the modal", reply)
		}
	})
	t.Run("after a deferral", func(t *testing.T) {
		responder := &fakeResponder{}
		r := NewRouter(responder, discardLogger())
		r.Component("reminder/tz", deferredHandler(t, modal, nil))

		r.HandleEvent(t.Context(), componentEvent("reminder/tz"))

		if got := responder.order(); !slices.Equal(got, []string{"callback 6", "edit"}) {
			t.Fatalf("calls = %q, want the deferral then an edit", got)
		}
		if msg := responder.onlyEdit(t).msg; msg.Content != embed.CommandFailed {
			t.Errorf("edit = %+v, want %q", msg, embed.CommandFailed)
		}
	})
}

// Follow-ups go out after the reply, deferred or not, in the order the
// handler asked for them.
func TestRouterFollowUp(t *testing.T) {
	tests := []struct {
		name     string
		deferred bool
		want     []string
	}{
		{"after the callback", false, []string{"callback 4", "followup", "followup"}},
		{"after the edit", true, []string{"callback 5", "edit", "followup", "followup"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			responder := &fakeResponder{}
			r := NewRouter(responder, discardLogger())
			r.Command("daily", func(ctx context.Context, _ *discord.Interaction) (*discord.InteractionCallbackRequest, error) {
				if tt.deferred {
					_ = Defer(ctx)
				}
				FollowUp(ctx, discord.MessageRequest{Content: "first", Flags: discord.MessageFlagEphemeral})
				FollowUp(ctx, discord.MessageRequest{Content: "second"})
				return contentReply("the timer"), nil
			})

			r.HandleEvent(t.Context(), commandEvent(`{"id": "1", "name": "daily", "type": 1}`))

			if got := responder.order(); !slices.Equal(got, tt.want) {
				t.Fatalf("calls = %q, want %q", got, tt.want)
			}
			f := responder.followups
			if f[0].appID != 200 || f[0].token != "tok" || f[0].msg.Content != "first" || f[0].msg.Flags != discord.MessageFlagEphemeral ||
				f[1].msg.Content != "second" {
				t.Errorf("follow-ups = %+v, want both through application 200's webhook, the first ephemeral", f)
			}
		})
	}
}

// No follow-up goes out when the handler fails, even with its own reply, or
// when the reply itself can't be sent.
func TestRouterFollowUpSkipped(t *testing.T) {
	tests := []struct {
		name      string
		responder *fakeResponder
		err       error
	}{
		{"handler error with a reply", &fakeResponder{}, errors.New("database down")},
		{"reply not sent", &fakeResponder{err: errors.New("unknown interaction")}, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := NewRouter(tt.responder, discardLogger())
			r.Command("daily", func(ctx context.Context, _ *discord.Interaction) (*discord.InteractionCallbackRequest, error) {
				FollowUp(ctx, discord.MessageRequest{Content: "offer"})
				return contentReply("the timer"), tt.err
			})

			r.HandleEvent(t.Context(), commandEvent(`{"id": "1", "name": "daily", "type": 1}`))

			if got := tt.responder.order(); !slices.Equal(got, []string{"callback 4"}) {
				t.Fatalf("calls = %q, want only the callback", got)
			}
		})
	}
}

// What a handler asks for with AfterReply runs once everything else has been
// sent, in order, with the interaction's context.
func TestRouterAfterReply(t *testing.T) {
	tests := []struct {
		name      string
		responder *fakeResponder
		err       error // the handler's
		want      []string
	}{
		{"after the reply and its follow-up", &fakeResponder{}, nil, []string{"callback 5", "edit", "followup", "after 1", "after 2"}},
		{"not when the handler failed", &fakeResponder{}, errors.New("database down"), []string{"callback 5", "edit"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var got []string
			after := func(name string) func(context.Context) {
				return func(ctx context.Context) {
					if _, ok := ctx.Deadline(); !ok || ctx.Err() != nil {
						t.Errorf("%s: context err %v, want a live one that ends with the token", name, ctx.Err())
					}
					if len(got) == 0 {
						got = tt.responder.order()
					}
					got = append(got, name)
				}
			}
			r := NewRouter(tt.responder, discardLogger())
			r.Command("personal_bests", func(ctx context.Context, _ *discord.Interaction) (*discord.InteractionCallbackRequest, error) {
				_ = Defer(ctx)
				AfterReply(ctx, after("after 1"))
				AfterReply(ctx, after("after 2"))
				FollowUp(ctx, discord.MessageRequest{Content: "offer"})
				return contentReply("your bests"), tt.err
			})
			r.HandleEvent(t.Context(), commandEvent(`{"id": "1", "name": "personal_bests", "type": 1}`))
			if len(got) == 0 {
				got = tt.responder.order()
			}
			if !slices.Equal(got, tt.want) {
				t.Errorf("order = %q, want %q", got, tt.want)
			}
		})
	}
}

// The solve is saved whether or not its reply arrives, so the work after it
// still runs.
func TestRouterAfterReplyNotSent(t *testing.T) {
	r := NewRouter(&fakeResponder{err: errors.New("unknown interaction")}, discardLogger())
	ran := false
	r.Command("delete_time", func(ctx context.Context, _ *discord.Interaction) (*discord.InteractionCallbackRequest, error) {
		AfterReply(ctx, func(context.Context) { ran = true })
		return contentReply("deleted"), nil
	})
	r.HandleEvent(t.Context(), commandEvent(`{"id": "1", "name": "delete_time", "type": 1}`))
	if !ran {
		t.Error("nothing ran after a reply that couldn't be sent, want it to run")
	}
}

// Outside a handler the router runs, FollowUp and AfterReply do nothing and
// PathValue finds nothing.
func TestFollowUpAndPathValueOutsideRouter(t *testing.T) {
	AfterReply(t.Context(), func(context.Context) { t.Error("AfterReply ran its function") })
	FollowUp(t.Context(), discord.MessageRequest{Content: "offer"})
	if got := PathValue(t.Context(), "id"); got != "" {
		t.Errorf("PathValue = %q, want empty", got)
	}
}
