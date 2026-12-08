package command

import (
	"context"

	"cubecrafter/app/adapter/discord"
	"cubecrafter/app/endpoints/embed"
)

// invite replies with a link that adds the bot to another server.
func invite(appID int64) Command {
	return Command{
		Definition: discord.ApplicationCommandRequest{
			Name:        "invite",
			Description: "Get the invite link to add the bot to your server",
			Type:        discord.CommandChatInput,
		},
		Handler: func(context.Context, *discord.Interaction) (*discord.InteractionCallbackRequest, error) {
			return embedReply(embed.Invite(appID)), nil
		},
	}
}
