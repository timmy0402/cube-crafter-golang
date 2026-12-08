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
	"time"

	"cubecrafter/app/adapter/discord"
	"cubecrafter/app/adapter/discord/gateway"
	"cubecrafter/app/endpoints/embed"
)

// interactionTimeout caps the work on one interaction at the lifetime of its
// token, after which nothing can be sent for it.
const interactionTimeout = 15 * time.Minute

// Handler answers one interaction. The router sends the returned reply as the
// interaction callback, within Discord's 3 seconds. A handler that returns an
// error gets a generic ephemeral error reply instead.
type Handler func(ctx context.Context, in *discord.Interaction) (*discord.InteractionCallbackRequest, error)

// Middleware wraps a Handler.
type Middleware func(Handler) Handler

// Responder sends an interaction callback. *discord.Service satisfies it.
type Responder interface {
	RespondInteraction(ctx context.Context, interactionID int64, token string, r discord.InteractionCallbackRequest) error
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

	var reply *discord.InteractionCallbackRequest
	if h, ok := r.commands[key]; !ok {
		log.Warn("endpoints: unknown command")
		reply = ephemeral(embed.UnknownCommand)
	} else {
		var err error
		reply, err = r.run(ctx, h, in)
		if err == nil && reply == nil {
			err = errors.New("endpoints: handler returned no reply")
		}
		if err != nil {
			log.Error("endpoints: command failed", "err", err)
			reply = ephemeral(embed.CommandFailed)
		}
	}

	if err := r.responder.RespondInteraction(ctx, in.ID, in.Token, *reply); err != nil {
		log.Error("endpoints: answer interaction", "err", err)
		return
	}
	log.Info("endpoints: interaction handled", "took", time.Since(start))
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
