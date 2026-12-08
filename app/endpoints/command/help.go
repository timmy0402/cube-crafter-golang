package command

import (
	"context"

	"cubecrafter/app/adapter/discord"
	"cubecrafter/app/endpoints/embed"
)

// help lists the bot's commands. It needs no deferral: the embed is static.
func help() Command {
	return Command{
		Definition: discord.ApplicationCommandRequest{
			Name:        "help",
			Description: "View all available commands",
			Type:        discord.CommandChatInput,
		},
		Handler: func(context.Context, *discord.Interaction) (*discord.InteractionCallbackRequest, error) {
			return embedReply(embed.Help()), nil
		},
	}
}
