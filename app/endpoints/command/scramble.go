package command

import (
	"context"
	"errors"

	"cubecrafter/app/adapter/discord"
	"cubecrafter/app/endpoints"
	"cubecrafter/app/endpoints/embed"
	"cubecrafter/app/usecase"
)

// scrambleImageFile is the name of the picture uploaded with /scramble.
const scrambleImageFile = "rubiks_cube.png"

// scramble is /scramble: a scramble of the chosen puzzle, with its picture.
// The Scrambler can be slow to start, so it defers first.
func scramble(uc GetScramble, prepareImage ImagePreparer) Command {
	opt := puzzleOption("Choose the scramble type")
	opt.Required = true
	return Command{
		Definition: discord.ApplicationCommandRequest{
			Name:        "scramble",
			Description: "Generate a Rubik's Cube scramble",
			Type:        discord.CommandChatInput,
			Options:     []discord.CommandOptionRequest{opt},
		},
		Handler: func(ctx context.Context, in *discord.Interaction) (*discord.InteractionCallbackRequest, error) {
			p, err := puzzleFrom(in)
			if err != nil {
				return nil, err
			}
			if err := endpoints.Defer(ctx); err != nil {
				return nil, err
			}
			s, err := uc.Execute(ctx, p)
			switch {
			case errors.Is(err, usecase.ErrScramblerUnavailable):
				return textReply(embed.ScrambleFailed), err
			case err != nil:
				return nil, err
			}
			img, err := prepareImage(s.Image)
			if err != nil {
				return nil, err
			}
			return &discord.InteractionCallbackRequest{
				Type: discord.CallbackChannelMessage,
				Data: &discord.MessageRequest{
					Embeds: []discord.EmbedRequest{embed.Scramble(p, s.Text, scrambleImageFile)},
					Files:  []discord.File{{Name: scrambleImageFile, Data: img}},
				},
			}, nil
		},
	}
}
