package command

import (
	"context"

	"cubecrafter/app/adapter/discord"
	"cubecrafter/app/endpoints"
	"cubecrafter/app/endpoints/embed"
)

// leaderboard is /leaderboard: today's daily challenge times of the server's
// members, fastest first. Outside a server it is refused before deferring, so
// only the user sees that. Everything after the deferral is public, the answer
// that nobody has entered today included.
func leaderboard(uc Leaderboard) Command {
	return Command{
		Definition: discord.ApplicationCommandRequest{
			Name:        "leaderboard",
			Description: "Get daily leaderboard in your server",
			Type:        discord.CommandChatInput,
		},
		Handler: func(ctx context.Context, in *discord.Interaction) (*discord.InteractionCallbackRequest, error) {
			if in.GuildID == 0 {
				return ephemeralReply(embed.GuildOnly), nil
			}
			// A large server's member list takes one call per 1,000 members.
			if err := endpoints.Defer(ctx); err != nil {
				return nil, err
			}
			res, err := uc.Execute(ctx, in.GuildID)
			if err != nil {
				return nil, err
			}
			if len(res.Standings) == 0 {
				return textReply(embed.NoDailySolvesToday), nil
			}
			return embedReply(embed.Leaderboard(res.GuildName, res.Standings)), nil
		},
	}
}
