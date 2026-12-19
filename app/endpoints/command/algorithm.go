package command

import (
	"context"
	"fmt"

	"cubecrafter/app/adapter/discord"
	"cubecrafter/app/catalog"
	"cubecrafter/app/endpoints/component"
)

// oll is /oll: the OLL algorithms, a group at a time, with their pictures.
func oll(images catalog.Images) Command {
	return algorithms(catalog.OLL, "View all OLL algorithms", images)
}

// pll is /pll: the PLL algorithms, a group at a time, with their pictures.
func pll(images catalog.Images) Command {
	return algorithms(catalog.PLL, "View all PLL algorithms", images)
}

// algorithms is the command for set s. Its optional "arg" option jumps
// straight to a group; without it, the reply asks for one. Everything it shows
// is in memory, so it answers at once, publicly, with no deferral.
func algorithms(s catalog.Set, description string, images catalog.Images) Command {
	groups := catalog.Groups(s)
	choices := make([]discord.OptionChoiceRequest, len(groups))
	for i, g := range groups {
		choices[i] = discord.OptionChoiceRequest{Name: g.Name, Value: g.Slug}
	}
	return Command{
		Definition: discord.ApplicationCommandRequest{
			Name:        s.Key(),
			Description: description,
			Type:        discord.CommandChatInput,
			Options: []discord.CommandOptionRequest{{
				Type:        discord.OptionString,
				Name:        "arg",
				Description: "Optional: Jump to a specific group",
				Choices:     choices,
			}},
		},
		Handler: func(_ context.Context, in *discord.Interaction) (*discord.InteractionCallbackRequest, error) {
			slug, chosen, err := in.Data.StringOption("arg")
			if err != nil {
				return nil, err
			}
			var g catalog.Group
			if chosen {
				var ok bool
				if g, ok = catalog.GroupBySlug(s, slug); !ok {
					// Discord sends only the choices registered, so this is a
					// command left over from an older registration.
					return nil, fmt.Errorf("command: /%s: unknown group %q", s.Key(), slug)
				}
			}
			msg := component.AlgorithmView(s, in.User.ID, g, 0, images)
			return &discord.InteractionCallbackRequest{Type: discord.CallbackChannelMessage, Data: &msg}, nil
		},
	}
}
