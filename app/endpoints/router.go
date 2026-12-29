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
// longer calls Defer first, and its reply then replaces the "thinking…", or,
// for a component, the message the component is on.
//
// A reply is a message (Data), a modal (Modal), or, for a component, a bare
// CallbackDeferredUpdateMessage, which acknowledges the click and changes
// nothing.
//
// The router logs a returned error. With no reply, the user gets a generic
// error reply instead. With a reply, the user gets that reply: a failure the
// handler has its own words for, such as the Scrambler being down.
type Handler func(ctx context.Context, in *discord.Interaction) (*discord.InteractionCallbackRequest, error)

// Middleware wraps a Handler.
type Middleware func(Handler) Handler

// Responder sends an interaction callback, edits the reply after a deferral,
// and sends follow-up messages. *discord.Service satisfies it.
type Responder interface {
	RespondInteraction(ctx context.Context, interactionID int64, token string, r discord.InteractionCallbackRequest) error
	EditOriginalResponse(ctx context.Context, appID int64, token string, m discord.MessageRequest) error
	SendFollowup(ctx context.Context, appID int64, token string, m discord.MessageRequest) error
}

// Context keys of the interaction being handled.
type (
	deferKey      struct{} // its *deferral
	followupsKey  struct{} // its *followups
	afterKey      struct{} // its *afterReply
	pathValuesKey struct{} // the map of PathValue
)

// deferral acknowledges one interaction with a "thinking…" reply, at most
// once.
type deferral struct {
	send func(private bool) error

	mu      sync.Mutex
	done    bool  // send was called
	private bool  // only the user sees the reply
	err     error // what send returned
}

func (d *deferral) do(private bool) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if !d.done {
		d.done, d.private, d.err = true, private, d.send(private)
	}
	return d.err
}

func (d *deferral) state() (deferred, private bool, err error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.done, d.private, d.err
}

// Defer acknowledges the interaction being handled at once, for a handler
// about to do something that can take longer than Discord's 3 seconds, such
// as calling the Scrambler or saving a solve. For a command it shows a public
// "thinking…", which the reply the handler then returns replaces. For a
// component it shows nothing, and the reply then edits the message the
// component is on. Either way the reply must come within the token's 15
// minutes. Calls after the first do nothing. Outside a handler the router
// runs, such as in a handler's unit test, Defer does nothing and returns nil.
//
// After Defer, every reply is public: Discord keeps the visibility the
// deferral set. So a handler refuses with an ephemeral reply before it
// defers, and the router's own error reply after a deferral is public. A
// modal can't follow a deferral.
func Defer(ctx context.Context) error { return deferReply(ctx, false) }

// DeferPrivate is Defer for a command whose answer only its user may see. It
// shows them a private "thinking…", and every reply after it stays private,
// flagged ephemeral or not, the router's own error reply included. So a
// refusal the handler can only make after the slow part stays private too.
//
// The first deferral decides: after Defer, DeferPrivate changes nothing. A
// message sent with FollowUp has its own visibility.
func DeferPrivate(ctx context.Context) error { return deferReply(ctx, true) }

func deferReply(ctx context.Context, private bool) error {
	d, ok := ctx.Value(deferKey{}).(*deferral)
	if !ok {
		return nil
	}
	return d.do(private)
}

// followups holds the messages a handler asked to send after its reply.
type followups struct {
	mu   sync.Mutex
	msgs []discord.MessageRequest
}

func (f *followups) add(m discord.MessageRequest) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.msgs = append(f.msgs, m)
}

func (f *followups) take() []discord.MessageRequest {
	f.mu.Lock()
	defer f.mu.Unlock()
	msgs := f.msgs
	f.msgs = nil
	return msgs
}

// FollowUp asks the router to send m as another message once the handler's
// reply has gone out, such as an offer shown under the reply. Unlike an edit,
// a follow-up can be ephemeral when the reply is not. Nothing is sent if the
// handler returns an error, or if its reply fails. Outside a handler the
// router runs, FollowUp does nothing.
func FollowUp(ctx context.Context, m discord.MessageRequest) {
	if f, ok := ctx.Value(followupsKey{}).(*followups); ok {
		f.add(m)
	}
}

// afterReply holds what a handler asked to run after its reply.
type afterReply struct {
	mu  sync.Mutex
	fns []func(context.Context)
}

// AfterReply asks the router to run fn once the handler's reply has gone out,
// for work the reply doesn't depend on, and mustn't wait for, such as changing
// the user's roles after a solve. fn runs even if sending the reply failed, but
// not if the handler returned an error. Its context ends with the
// interaction's token, not at shutdown, which waits for fn: fn has to end soon
// by itself then. Outside a handler the router runs, AfterReply does nothing.
func AfterReply(ctx context.Context, fn func(ctx context.Context)) {
	a, ok := ctx.Value(afterKey{}).(*afterReply)
	if !ok {
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	a.fns = append(a.fns, fn)
}

// run runs everything that was asked for, in order.
func (a *afterReply) run(ctx context.Context) {
	a.mu.Lock()
	fns := a.fns
	a.fns = nil
	a.mu.Unlock()
	for _, fn := range fns {
		fn(ctx)
	}
}

// PathValue returns the part of the custom ID that {name} matched in the
// pattern of the component route being handled, or "" if there is none.
func PathValue(ctx context.Context, name string) string {
	values, _ := ctx.Value(pathValuesKey{}).(map[string]string)
	return values[name]
}

// Router dispatches slash commands by name and subcommand, and components and
// modal submits by custom ID. Register every route and middleware before the
// gateway starts: the router has no lock.
type Router struct {
	responder  Responder
	log        *slog.Logger
	commands   map[string]Handler
	components []componentRoute
	middleware []Middleware
	// onGuildJoin, when set, is told about each server the bot is added to.
	onGuildJoin GuildJoinHandler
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

// Component routes the component interactions and modal submits whose custom
// ID matches pattern to h. A pattern is a custom ID whose parts, between
// slashes, are either literal or a name in braces: "timer/{id}/stop". {id}
// matches any non-empty part without a slash. A last part written {name...}
// matches the rest of the ID, slashes included: "reminder/time/{tz...}". The
// handler reads what each name matched with PathValue. When several patterns
// match, the one registered first wins. It panics on a malformed pattern, or
// one registered twice.
func (r *Router) Component(pattern string, h Handler) {
	parts, err := parsePattern(pattern)
	if err != nil {
		panic(err)
	}
	if slices.ContainsFunc(r.components, func(c componentRoute) bool { return c.pattern == pattern }) {
		panic("endpoints: component " + pattern + " registered twice")
	}
	r.components = append(r.components, componentRoute{pattern: pattern, parts: parts, h: h})
}

// GuildJoinHandler is told about a server the bot has just been added to.
type GuildJoinHandler func(ctx context.Context, g discord.GuildCreate)

// guildJoinTimeout caps the work on one server the bot was added to.
const guildJoinTimeout = 30 * time.Second

// OnGuildJoin calls h for every server the bot is added to: a GUILD_CREATE
// the gateway marked Joined.
func (r *Router) OnGuildJoin(h GuildJoinHandler) {
	r.onGuildJoin = h
}

// HandleEvent satisfies gateway.Handler. It answers INTERACTION_CREATE, passes
// a joined GUILD_CREATE to the OnGuildJoin handler, and ignores every other
// event. The gateway runs it on its own goroutine.
func (r *Router) HandleEvent(ctx context.Context, ev gateway.Event) {
	if ev.Type == "GUILD_CREATE" && ev.Joined && r.onGuildJoin != nil {
		r.guildJoined(ctx, ev)
		return
	}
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

// guildJoined passes a server the bot was added to to the OnGuildJoin handler.
func (r *Router) guildJoined(ctx context.Context, ev gateway.Event) {
	g, err := discord.DecodeGuildCreate(ev.Data)
	if err != nil {
		r.log.Error("endpoints: dropping guild join", "err", err, "shard", ev.Shard, "seq", ev.Seq)
		return
	}
	ctx, cancel := context.WithTimeout(ctx, guildJoinTimeout)
	defer cancel()
	r.onGuildJoin(ctx, g)
}

// route is the handler of one interaction, and how the router treats it.
type route struct {
	kind      string // "command" or "component", for the log
	h         Handler
	found     bool
	values    map[string]string    // a component route's PathValues
	unknown   string               // the reply when there is no handler
	deferType discord.CallbackType // the callback Defer sends; DeferPrivate's is always a type 5
}

// route finds the handler of in. ok is false for an interaction type the
// router doesn't answer.
func (r *Router) route(in *discord.Interaction) (rt route, log *slog.Logger, ok bool) {
	switch in.Type {
	case discord.InteractionApplicationCommand:
		key := routeKey(in.Data)
		h, found := r.commands[key]
		return route{
			kind:      "command",
			h:         h,
			found:     found,
			unknown:   embed.UnknownCommand,
			deferType: discord.CallbackDeferredChannelMessage,
		}, r.log.With("command", key, "user", in.User.ID, "guild", in.GuildID, "interaction", in.ID), true
	case discord.InteractionComponent, discord.InteractionModalSubmit:
		rt := route{
			kind:    "component",
			unknown: embed.UnknownComponent,
			// A component's deferral shows nothing and its reply edits the
			// component's message. A modal submit has no message of its own
			// to edit, so it shows "thinking…" like a command.
			deferType: discord.CallbackDeferredUpdateMessage,
		}
		if in.Type == discord.InteractionModalSubmit {
			rt.deferType = discord.CallbackDeferredChannelMessage
		}
		for _, c := range r.components {
			if values, match := c.match(in.Component.CustomID); match {
				rt.h, rt.values, rt.found = c.h, values, true
				break
			}
		}
		return rt, r.log.With("component", in.Component.CustomID, "user", in.User.ID, "guild", in.GuildID, "interaction", in.ID), true
	}
	return route{}, nil, false
}

func (r *Router) handle(ctx context.Context, in *discord.Interaction) {
	rt, log, ok := r.route(in)
	if !ok {
		r.log.Warn("endpoints: unhandled interaction type", "type", in.Type, "interaction", in.ID)
		return
	}
	start := time.Now()

	d := &deferral{send: func(private bool) error {
		cb := discord.InteractionCallbackRequest{Type: rt.deferType}
		if private {
			cb = discord.InteractionCallbackRequest{
				Type: discord.CallbackDeferredChannelMessage,
				Data: &discord.MessageRequest{Flags: discord.MessageFlagEphemeral},
			}
		}
		return r.responder.RespondInteraction(ctx, in.ID, in.Token, cb)
	}}
	follow, after := &followups{}, &afterReply{}
	var (
		reply     *discord.InteractionCallbackRequest
		failed    bool // reply is the router's own error reply
		handlerOK bool // the handler returned a reply and no error
	)
	if !rt.found {
		log.Warn("endpoints: unknown " + rt.kind)
		reply = ephemeral(rt.unknown)
	} else {
		hctx := context.WithValue(ctx, deferKey{}, d)
		hctx = context.WithValue(hctx, followupsKey{}, follow)
		hctx = context.WithValue(hctx, afterKey{}, after)
		hctx = context.WithValue(hctx, pathValuesKey{}, rt.values)
		var err error
		reply, err = r.run(hctx, rt.h, in)
		hasReply := isReply(reply)
		if err == nil && !hasReply {
			err = errors.New("endpoints: handler returned no reply")
		}
		handlerOK = err == nil
		if err != nil {
			log.Error("endpoints: "+rt.kind+" failed", "err", err, "replied", hasReply)
			if !hasReply {
				reply, failed = ephemeral(embed.CommandFailed), true
			}
		}
	}

	deferred, private, err := d.state()
	switch {
	case !deferred:
		err = r.responder.RespondInteraction(ctx, in.ID, in.Token, *reply)
	case err != nil:
		// Without the deferral the token is most likely spent: nothing more
		// can be sent.
		log.Error("endpoints: defer interaction", "err", err)
		return
	case reply.Data != nil:
		msg := *reply.Data
		// An edit can't set the flag: the deferral has decided who sees it.
		if msg.Flags&discord.MessageFlagEphemeral != 0 {
			if !failed && !private {
				log.Warn("endpoints: ephemeral reply after a deferral is shown to everyone")
			}
			msg.Flags &^= discord.MessageFlagEphemeral
		}
		err = r.responder.EditOriginalResponse(ctx, in.ApplicationID, in.Token, msg)
	case reply.Modal != nil:
		log.Error("endpoints: a modal can't follow a deferral")
		handlerOK = false
		err = r.responder.EditOriginalResponse(ctx, in.ApplicationID, in.Token, discord.MessageRequest{Content: embed.CommandFailed})
	default:
		// A bare acknowledgement after a deferral: the deferral already was
		// one, so nothing changes.
	}
	if err != nil {
		log.Error("endpoints: answer interaction", "err", err, "deferred", deferred)
	} else {
		if handlerOK {
			for _, m := range follow.take() {
				if err := r.responder.SendFollowup(ctx, in.ApplicationID, in.Token, m); err != nil {
					log.Error("endpoints: send follow-up", "err", err)
				}
			}
		}
		log.Info("endpoints: interaction handled", "took", time.Since(start), "deferred", deferred)
	}
	if handlerOK {
		after.run(ctx)
	}
}

// isReply reports whether a handler's reply is something the router can send:
// a message, a modal, or a bare acknowledgement of a component.
func isReply(r *discord.InteractionCallbackRequest) bool {
	return r != nil && (r.Data != nil || r.Modal != nil || r.Type == discord.CallbackDeferredUpdateMessage)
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

// ephemeral is a text reply only the user who used the command sees.
func ephemeral(content string) *discord.InteractionCallbackRequest {
	return &discord.InteractionCallbackRequest{
		Type: discord.CallbackChannelMessage,
		Data: &discord.MessageRequest{Content: content, Flags: discord.MessageFlagEphemeral},
	}
}
