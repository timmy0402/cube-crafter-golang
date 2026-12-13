// Package endpoints routes interactions from Discord to their handlers and
// sends each handler's reply as the interaction callback.
package endpoints

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"runtime/debug"
	"slices"
	"strings"
	"sync"
	"time"

	"cubecrafter/app/adapter/discord"
	"cubecrafter/app/adapter/discord/gateway"
	"cubecrafter/app/endpoints/embed"
)

// interactionTimeout caps the work on one interaction at the lifetime of its
// token, after which nothing can be sent for it.
const interactionTimeout = 15 * time.Minute

// Handler answers one interaction. The router sends the returned reply as the
// interaction callback, within Discord's 3 seconds. A handler that may take
// longer calls Defer first, and its reply then replaces the "thinking…".
//
// The router logs a returned error. With no reply, the user gets a generic
// error reply instead. With a reply, the user gets that reply: a failure the
// handler has its own words for, such as the Scrambler being down.
type Handler func(ctx context.Context, in *discord.Interaction) (*discord.InteractionCallbackRequest, error)

// Middleware wraps a Handler.
type Middleware func(Handler) Handler

// Responder sends an interaction callback, and edits the reply after a
// deferral. *discord.Service satisfies it.
type Responder interface {
	RespondInteraction(ctx context.Context, interactionID int64, token string, r discord.InteractionCallbackRequest) error
	EditOriginalResponse(ctx context.Context, appID int64, token string, m discord.MessageRequest) error
}

// deferKey is the context key of the deferral of the interaction being
// handled.
type deferKey struct{}

// deferral acknowledges one interaction with a "thinking…" reply, at most
// once.
type deferral struct {
	send func() error

	mu   sync.Mutex
	done bool  // send was called
	err  error // what it returned
}

func (d *deferral) do() error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if !d.done {
		d.done, d.err = true, d.send()
	}
	return d.err
}

func (d *deferral) state() (deferred bool, err error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.done, d.err
}

// Defer answers the interaction being handled with a public "thinking…"
// reply, for a handler about to do something that can take longer than
// Discord's 3 seconds, such as calling the Scrambler. The reply the handler
// then returns replaces it, within the token's 15 minutes. Calls after the
// first do nothing. Outside a handler the router runs, such as in a handler's
// unit test, Defer does nothing and returns nil.
//
// After Defer, every reply is public: Discord keeps the visibility the
// deferral set. So a handler refuses with an ephemeral reply before it
// defers, and the router's own error reply after a deferral is public.
func Defer(ctx context.Context) error {
	d, ok := ctx.Value(deferKey{}).(*deferral)
	if !ok {
		return nil
	}
	return d.do()
}

// Router dispatches slash commands by name and subcommand. Register every
// route and middleware before the gateway starts: the router has no lock.
type Router struct {
	responder  Responder
	log        *slog.Logger
	commands   map[string]Handler
	middleware []Middleware
}

// NewRouter returns a router that answers through responder.
func NewRouter(responder Responder, logger *slog.Logger) *Router {
	return &Router{
		responder: responder,
		log:       logger,
		commands:  make(map[string]Handler),
	}
}

// Use adds middleware around every handler. The first one added runs first.
func (r *Router) Use(mw ...Middleware) {
	r.middleware = append(r.middleware, mw...)
}

// Command routes a slash command to h. key is the command's name, followed by
// its subcommand group and subcommand if it has them: "help", "reminder set".
func (r *Router) Command(key string, h Handler) {
	if _, dup := r.commands[key]; dup {
		panic("endpoints: command " + key + " registered twice")
	}
	r.commands[key] = h
}

// HandleEvent satisfies gateway.Handler. It answers INTERACTION_CREATE and
// ignores every other event. The gateway runs it on its own goroutine.
func (r *Router) HandleEvent(ctx context.Context, ev gateway.Event) {
	if ev.Type != "INTERACTION_CREATE" {
		r.log.Debug("gateway event", "type", ev.Type, "shard", ev.Shard, "seq", ev.Seq)
		return
	}
	in, err := discord.DecodeInteraction(ev.Data)
	if err != nil {
		// Without an ID and token there is no way to answer.
		r.log.Error("endpoints: dropping interaction", "err", err, "shard", ev.Shard, "seq", ev.Seq)
		return
	}
	ctx, cancel := context.WithTimeout(ctx, interactionTimeout)
	defer cancel()
	r.handle(ctx, &in)
}

func (r *Router) handle(ctx context.Context, in *discord.Interaction) {
	if in.Type != discord.InteractionApplicationCommand {
		r.log.Warn("endpoints: unhandled interaction type", "type", in.Type, "interaction", in.ID)
		return
	}
	start := time.Now()
	key := routeKey(in.Data)
	log := r.log.With("command", key, "user", in.User.ID, "guild", in.GuildID, "interaction", in.ID)

	d := &deferral{send: func() error {
		return r.responder.RespondInteraction(ctx, in.ID, in.Token, discord.InteractionCallbackRequest{
			Type: discord.CallbackDeferredChannelMessage,
		})
	}}
	var (
		reply  *discord.InteractionCallbackRequest
		failed bool // reply is the router's own error reply
	)
	if h, ok := r.commands[key]; !ok {
		log.Warn("endpoints: unknown command")
		reply = ephemeral(embed.UnknownCommand)
	} else {
		var err error
		reply, err = r.run(context.WithValue(ctx, deferKey{}, d), h, in)
		hasReply := reply != nil && reply.Data != nil
		if err == nil && !hasReply {
			err = errors.New("endpoints: handler returned no reply")
		}
		if err != nil {
			log.Error("endpoints: command failed", "err", err, "replied", hasReply)
			if !hasReply {
				reply, failed = ephemeral(embed.CommandFailed), true
			}
		}
	}

	deferred, err := d.state()
	switch {
	case !deferred:
		err = r.responder.RespondInteraction(ctx, in.ID, in.Token, *reply)
	case err != nil:
		// Without the deferral the token is most likely spent: nothing more
		// can be sent.
		log.Error("endpoints: defer interaction", "err", err)
		return
	default:
		msg := *reply.Data
		if msg.Flags&discord.MessageFlagEphemeral != 0 {
			if !failed {
				log.Warn("endpoints: ephemeral reply after a deferral is shown to everyone")
			}
			msg.Flags &^= discord.MessageFlagEphemeral
		}
		err = r.responder.EditOriginalResponse(ctx, in.ApplicationID, in.Token, msg)
	}
	if err != nil {
		log.Error("endpoints: answer interaction", "err", err, "deferred", deferred)
		return
	}
	log.Info("endpoints: interaction handled", "took", time.Since(start), "deferred", deferred)
}

// run calls h inside the middleware, turning a panic into an error so the
// user still gets a reply.
func (r *Router) run(ctx context.Context, h Handler, in *discord.Interaction) (reply *discord.InteractionCallbackRequest, err error) {
	defer func() {
		if p := recover(); p != nil {
			reply, err = nil, fmt.Errorf("endpoints: handler panicked: %v\n%s", p, debug.Stack())
		}
	}()
	for _, mw := range slices.Backward(r.middleware) {
		h = mw(h)
	}
	return h(ctx, in)
}

// routeKey is the command's name followed by its subcommand group and
// subcommand, if any. A subcommand is always the only option at its level.
func routeKey(d discord.CommandData) string {
	parts := []string{d.Name}
	opts := d.Options
	for len(opts) == 1 && (opts[0].Type == discord.OptionSubCommandGroup || opts[0].Type == discord.OptionSubCommand) {
		parts = append(parts, opts[0].Name)
		opts = opts[0].Options
	}
	return strings.Join(parts, " ")
}

// ephemeral is a text reply only the user who used the command can see.
func ephemeral(content string) *discord.InteractionCallbackRequest {
	return &discord.InteractionCallbackRequest{
		Type: discord.CallbackChannelMessage,
		Data: &discord.MessageRequest{Content: content, Flags: discord.MessageFlagEphemeral},
	}
}
