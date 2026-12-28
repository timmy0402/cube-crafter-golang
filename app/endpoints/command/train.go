package command

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"cubecrafter/app/adapter/discord"
	"cubecrafter/app/catalog"
	"cubecrafter/app/endpoints"
	"cubecrafter/app/endpoints/component"
	"cubecrafter/app/endpoints/embed"
)

// train is /train: a scramble that leads to a case of an algorithm set, the one
// the user names or a random one, with a button for its algorithm and one for
// the next scramble. A case is typed, since OLL and F2L have more than the 25
// choices an option can list. Asking the Scrambler takes two requests, so it
// defers first, but after it has checked the case, so that a refusal is private.
func train(uc GetTrainerCase) Command {
	choices := make([]discord.OptionChoiceRequest, len(catalog.TrainerSets))
	for i, s := range catalog.TrainerSets {
		choices[i] = discord.OptionChoiceRequest{Name: s.Name(), Value: s.Key()}
	}
	return Command{
		Definition: discord.ApplicationCommandRequest{
			Name:        "train",
			Description: "Practice an algorithm set with scrambles that lead to its cases",
			Type:        discord.CommandChatInput,
			Options: []discord.CommandOptionRequest{
				{
					Type:        discord.OptionString,
					Name:        "set",
					Description: "Choose the algorithm set",
					Required:    true,
					Choices:     choices,
				},
				{
					Type:        discord.OptionString,
					Name:        "case",
					Description: "Optional: One case to practice, such as T or 21. Random cases without it",
				},
			},
		},
		Handler: func(ctx context.Context, in *discord.Interaction) (*discord.InteractionCallbackRequest, error) {
			s, err := trainerSetFrom(in)
			if err != nil {
				return nil, err
			}
			id, chosen, err := in.Data.StringOption("case")
			if err != nil {
				return nil, err
			}
			var c catalog.Case
			if chosen {
				var ok bool
				if c, ok = catalog.FindCase(s, strings.TrimSpace(id)); !ok {
					return ephemeralReply(embed.UnknownCase(s)), nil
				}
			}
			if err := endpoints.Defer(ctx); err != nil {
				return nil, err
			}
			msg, err := component.TrainView(ctx, uc, s, in.User.ID, c.ID)
			return &discord.InteractionCallbackRequest{Type: discord.CallbackChannelMessage, Data: &msg}, err
		},
	}
}

// trainerSetFrom returns the algorithm set the user chose.
func trainerSetFrom(in *discord.Interaction) (catalog.Set, error) {
	key, ok, err := in.Data.StringOption("set")
	if err != nil {
		return 0, err
	}
	if !ok {
		return 0, errors.New("command: the required set option is missing")
	}
	s, ok := catalog.ParseSet(key)
	if !ok {
		// Discord sends only the choices registered, so this is a command left
		// over from an older registration.
		return 0, fmt.Errorf("command: /train: unknown set %q", key)
	}
	return s, nil
}
