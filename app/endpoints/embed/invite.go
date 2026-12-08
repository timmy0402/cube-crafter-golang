package embed

import (
	"fmt"

	"cubecrafter/app/adapter/discord"
)

// Invite is the /invite embed, with a link that adds the application with
// this ID to a server.
func Invite(appID int64) discord.EmbedRequest {
	url := fmt.Sprintf("https://discord.com/oauth2/authorize?client_id=%d", appID)
	return discord.EmbedRequest{
		Title:       "Invite Cube Crafter to Your Server!",
		Description: "Click [this link](" + url + ") to add the bot and start tracking your solves in your own server!",
		Color:       ColorGreen,
	}
}
