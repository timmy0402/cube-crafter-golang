// Package command holds the slash commands, one file each. All is the single
// list that both registration and routing use.
package command

import (
	"cubecrafter/app/adapter/discord"
	"cubecrafter/app/endpoints"
)

// Command is a slash command's definition, as registered with Discord, and
// the handler the router sends it to.
type Command struct {
	Definition discord.ApplicationCommandRequest
	Handler    endpoints.Handler
}

// Deps is what the handlers need from the rest of the bot.
type Deps struct {
	AppID int64 // the bot's application ID, for the invite link
}

// All returns every command the bot has.
func All(deps Deps) []Command {
	return []Command{
		help(),
		invite(deps.AppID),
	}
}

// Definitions returns the definitions of cmds, for registration.
func Definitions(cmds []Command) []discord.ApplicationCommandRequest {
	defs := make([]discord.ApplicationCommandRequest, len(cmds))
	for i, c := range cmds {
		defs[i] = c.Definition
	}
	return defs
}

// embedReply is a public reply with one embed.
func embedReply(e discord.EmbedRequest) *discord.InteractionCallbackRequest {
	return &discord.InteractionCallbackRequest{
		Type: discord.CallbackChannelMessage,
		Data: &discord.MessageRequest{Embeds: []discord.EmbedRequest{e}},
	}
}
