package command

import (
	"context"

	"cubecrafter/app/adapter/discord"
	"cubecrafter/app/domain/level"
	"cubecrafter/app/domain/solve"
	"cubecrafter/app/endpoints/embed"
	"cubecrafter/app/endpoints/levelrole"
)

// personalBests is /personal_bests: the user's best single, Ao5 and Ao12 for
// a puzzle. For the 3x3 it also shows their level, and checks that they have
// its role: a member can use it to get the role without saving a solve.
func personalBests(uc PersonalBests, levelRoles *levelrole.Check) Command {
	return Command{
		Definition: discord.ApplicationCommandRequest{
			Name:        "personal_bests",
			Description: "View your personal best times for each puzzle",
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
			case res.Bests == solve.PersonalBests{}:
				return ephemeralReply(embed.NoPersonalBests(p)), nil
			}
			if p == level.Puzzle {
				levelRoles.AfterReply(ctx, in)
			}
			return embedReply(embed.PersonalBests(in.User.Username, p, res.Bests)), nil
		},
	}
}
