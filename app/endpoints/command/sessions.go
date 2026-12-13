package command

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"cubecrafter/app/adapter/discord"
	"cubecrafter/app/domain/puzzle"
	"cubecrafter/app/endpoints"
	"cubecrafter/app/endpoints/embed"
	"cubecrafter/app/usecase"
)

// maxContentLength is the most characters a message's content may have.
const maxContentLength = 2000

// sessions is /sessions: several scrambles of one cube, as text. A count the
// puzzle doesn't allow is refused before deferring, so only the user sees the
// refusal.
func sessions(uc GetSessions) Command {
	offered := slices.DeleteFunc(puzzle.All(), func(p puzzle.Puzzle) bool { return p.SessionsCap() == 0 })
	puzzleOpt := puzzleOptionOf("Choose the puzzle type (NxN only)", offered)
	puzzleOpt.Required = true
	return Command{
		Definition: discord.ApplicationCommandRequest{
			Name:        "sessions",
			Description: "Generate multiple scrambles of the same puzzle",
			Type:        discord.CommandChatInput,
			Options: []discord.CommandOptionRequest{
				puzzleOpt,
				{
					Type:        discord.OptionInteger,
					Name:        "count",
					Description: "Number of scrambles (max varies by puzzle: 10 for 2-4x4, 7 for 5x5, 6 for 6x6, 5 for 7x7)",
					Required:    true,
					MinValue:    new(1),
					MaxValue:    new(puzzle.MaxSessionsCap()),
				},
			},
		},
		Handler: func(ctx context.Context, in *discord.Interaction) (*discord.InteractionCallbackRequest, error) {
			p, err := puzzleFrom(in)
			if err != nil {
				return nil, err
			}
			count, ok, err := in.Data.IntOption("count")
			if err != nil {
				return nil, err
			}
			if !ok {
				return nil, errors.New("command: the required count option is missing")
			}
			n := int(count)
			err = p.CheckSessions(n)
			switch {
			case errors.Is(err, puzzle.ErrTooManyScrambles):
				return ephemeralReply(embed.TooManyScrambles(p.SessionsCap(), n)), nil
			case err != nil:
				return nil, err
			}

			if err := endpoints.Defer(ctx); err != nil {
				return nil, err
			}
			scrambles, err := uc.Execute(ctx, p, n)
			switch {
			case errors.Is(err, usecase.ErrScramblerUnavailable):
				return textReply(embed.ScrambleFailed), err
			case err != nil:
				return nil, err
			}
			text := strings.Join(scrambles, "\n\n")
			if l := utf8.RuneCountInString(text); l > maxContentLength {
				return nil, fmt.Errorf("command: %d scrambles of %v are %d characters, over Discord's %d", n, p, l, maxContentLength)
			}
			return textReply(text), nil
		},
	}
}
