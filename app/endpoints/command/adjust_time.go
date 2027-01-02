package command

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"cubecrafter/app/adapter/discord"
	"cubecrafter/app/domain/solve"
	"cubecrafter/app/endpoints/embed"
	"cubecrafter/app/endpoints/levelrole"
	"cubecrafter/app/usecase"
)

// adjustChoice is one choice of /adjust_time's "operation" option: its label,
// the value Discord sends back, and the change it makes.
type adjustChoice struct {
	label, value string
	op           usecase.AdjustOp
}

var adjustChoices = []adjustChoice{
	{"+2 seconds", "plus2", usecase.AdjustPlus2},
	{"DNF", "dnf", usecase.AdjustDNF},
}

// adjustTime is /adjust_time: adds a +2 to one of the user's solves, or marks
// it as a DNF, by the ID /time shows. The user's level may drop with it.
func adjustTime(uc AdjustSolve, levelRoles *levelrole.Check) Command {
	choices := make([]discord.OptionChoiceRequest, len(adjustChoices))
	for i, o := range adjustChoices {
		choices[i] = discord.OptionChoiceRequest{Name: o.label, Value: o.value}
	}
	return Command{
		Definition: discord.ApplicationCommandRequest{
			Name:        "adjust_time",
			Description: "Adjust a specific solve time by ID",
			Type:        discord.CommandChatInput,
			Options: []discord.CommandOptionRequest{
				timeIDOption("The ID of the time to adjust (found in /time)"),
				{
					Type:        discord.OptionString,
					Name:        "operation",
					Description: "Choose either +2 seconds or DNF",
					Required:    true,
					Choices:     choices,
				},
			},
		},
		Handler: func(ctx context.Context, in *discord.Interaction) (*discord.InteractionCallbackRequest, error) {
			id, err := timeIDFrom(in)
			if err != nil {
				return nil, err
			}
			value, _, err := in.Data.StringOption("operation")
			if err != nil {
				return nil, err
			}
			i := slices.IndexFunc(adjustChoices, func(c adjustChoice) bool { return c.value == value })
			if i < 0 {
				return nil, fmt.Errorf("command: adjust_time: unknown operation %q", value)
			}

			res, err := uc.Execute(ctx, usecase.AdjustSolveInput{
				DiscordID: in.User.ID, Username: in.User.Username, TimeID: id, Op: adjustChoices[i].op,
			})
			switch {
			case errors.Is(err, usecase.ErrSolveNotFound), errors.Is(err, usecase.ErrNotYourSolve):
				return ephemeralReply(embed.TimeNotAccessible), nil
			case errors.Is(err, solve.ErrAlreadyPlus2):
				return ephemeralReply(embed.AlreadyPlus2), nil
			case errors.Is(err, solve.ErrPlus2OnDNF):
				return ephemeralReply(embed.Plus2OnDNF), nil
			case err != nil:
				return nil, err
			}
			levelRoles.AfterReply(ctx, in)
			return textReply(embed.Adjusted(id, res.Before, res.After)), nil
		},
	}
}
