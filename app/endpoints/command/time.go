package command

import (
	"context"

	"cubecrafter/app/adapter/discord"
	"cubecrafter/app/endpoints/embed"
)

// solveTimes is /time: the user's latest solves of a puzzle, with their
// current Ao5 and Ao12.
func solveTimes(uc SolveHistory) Command {
	return Command{
		Definition: discord.ApplicationCommandRequest{
			Name:        "time",
			Description: "Display your recent solve times and averages",
			Type:        discord.CommandChatInput,
			Options:     []discord.CommandOptionRequest{puzzleOption("Optional: Filter by puzzle type (3x3, 4x4, etc.)")},
		},
		Handler: func(ctx context.Context, in *discord.Interaction) (*discord.InteractionCallbackRequest, error) {
			p, err := puzzleFrom(in)
			if err != nil {
				return nil, err
			}
			res, err := uc.Execute(ctx, in.User.ID, p)
			switch {
			case err != nil:
				return nil, err
			case !res.Registered:
				return ephemeralReply(embed.NoSolvesYet), nil
			case len(res.Attempts) == 0:
				return ephemeralReply(embed.NoSolveHistory(p)), nil
			}
			return embedReply(embed.SolveTimes(in.User.Username, p, res.Attempts, res.Ao5, res.Ao12)), nil
		},
	}
}
