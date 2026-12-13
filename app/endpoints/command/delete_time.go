package command

import (
	"context"
	"errors"

	"cubecrafter/app/adapter/discord"
	"cubecrafter/app/endpoints/embed"
	"cubecrafter/app/usecase"
)

// deleteTime is /delete_time: deletes one of the user's solves, by the ID
// /time shows.
func deleteTime(uc DeleteSolve) Command {
	return Command{
		Definition: discord.ApplicationCommandRequest{
			Name:        "delete_time",
			Description: "Delete a specific solve time by ID",
			Type:        discord.CommandChatInput,
			Options:     []discord.CommandOptionRequest{timeIDOption("The ID of the time to delete (found in /time)")},
		},
		Handler: func(ctx context.Context, in *discord.Interaction) (*discord.InteractionCallbackRequest, error) {
			id, err := timeIDFrom(in)
			if err != nil {
				return nil, err
			}
			err = uc.Execute(ctx, usecase.DeleteSolveInput{DiscordID: in.User.ID, Username: in.User.Username, TimeID: id})
			switch {
			case errors.Is(err, usecase.ErrSolveNotFound):
				return ephemeralReply(embed.TimeIDNotFound), nil
			case errors.Is(err, usecase.ErrNotYourSolve):
				return ephemeralReply(embed.NotYourTime), nil
			case err != nil:
				return nil, err
			}
			return textReply(embed.Deleted(id)), nil
		},
	}
}
