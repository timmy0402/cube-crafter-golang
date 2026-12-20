// Package event holds what the bot does on gateway events that aren't
// interactions.
package event

import (
	"cmp"
	"context"
	"errors"
	"log/slog"
	"net/http"
	"slices"

	"cubecrafter/app/adapter/discord"
	"cubecrafter/app/endpoints"
	"cubecrafter/app/endpoints/embed"
)

// MessageSender posts a message in a channel. *discord.Service satisfies it.
type MessageSender interface {
	SendMessage(ctx context.Context, channelID int64, m discord.MessageRequest) error
}

// BotUser knows the bot's own user ID. *gateway.Manager satisfies it.
type BotUser interface {
	UserID() int64
}

// welcomePermissions is what the bot needs in a channel to post the welcome
// embed there: to see it, to post in it, and to show an embed.
const welcomePermissions = discord.PermissionViewChannel | discord.PermissionSendMessages | discord.PermissionEmbedLinks

// Welcome returns the handler for a server the bot was just added to: it
// posts the welcome embed in the server's system channel, or else in its first
// text channel the bot may post in. Where it may post nowhere, it only logs.
func Welcome(sender MessageSender, bot BotUser, log *slog.Logger) endpoints.GuildJoinHandler {
	return func(ctx context.Context, g discord.GuildCreate) {
		log := log.With("guild", g.ID)
		log.Info("event: joined guild", "name", g.Name)
		botID := bot.UserID()
		if botID != g.OwnerID && !slices.ContainsFunc(g.Members, func(m discord.Member) bool { return m.UserID == botID }) {
			// Discord sends the bot's own member with the event, so its roles
			// should be known.
			log.Warn("event: the bot's member is missing from GUILD_CREATE, skipping welcome", "bot", botID)
			return
		}
		ch, ok := welcomeChannel(g, botID)
		if !ok {
			log.Info("event: no channel to post the welcome in")
			return
		}
		err := sender.SendMessage(ctx, ch, discord.MessageRequest{Embeds: []discord.EmbedRequest{embed.Welcome()}})
		if apiErr, ok := errors.AsType[*discord.APIError](err); ok && apiErr.Status == http.StatusForbidden {
			log.Info("event: welcome refused", "channel", ch, "err", err)
			return
		}
		if err != nil {
			log.Warn("event: welcome failed", "channel", ch, "err", err)
			return
		}
		log.Info("event: welcome sent", "channel", ch)
	}
}

// welcomeChannel picks where to post the welcome: the system channel if the
// bot may post there, otherwise the first text or announcement channel, in
// the order Discord's app lists them, where it may.
func welcomeChannel(g discord.GuildCreate, botID int64) (int64, bool) {
	canPost := func(ch discord.Channel) bool {
		p, ok := g.ChannelPermissions(botID, ch)
		return ok && p.Has(welcomePermissions)
	}
	if i := slices.IndexFunc(g.Channels, func(c discord.Channel) bool { return c.ID == g.SystemChannelID }); i >= 0 && canPost(g.Channels[i]) {
		return g.SystemChannelID, true
	}
	var text []discord.Channel
	for _, c := range g.Channels {
		if c.Type == discord.ChannelGuildText || c.Type == discord.ChannelGuildAnnouncement {
			text = append(text, c)
		}
	}
	slices.SortFunc(text, func(a, b discord.Channel) int {
		return cmp.Or(cmp.Compare(a.Position, b.Position), cmp.Compare(a.ID, b.ID))
	})
	if i := slices.IndexFunc(text, canPost); i >= 0 {
		return text[i].ID, true
	}
	return 0, false
}
