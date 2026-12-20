package embed

import "cubecrafter/app/adapter/discord"

// Welcome is the embed the bot posts in a server it has just been added to.
func Welcome() discord.EmbedRequest {
	return discord.EmbedRequest{
		Title: "Welcome to Cube Crafter",
		Description: "Thank you for using Cube Crafter — use /help to learn more " +
			"and join our support [server](https://discord.com/invite/sq4Qa9vavc) if you need more assistance.",
	}
}
