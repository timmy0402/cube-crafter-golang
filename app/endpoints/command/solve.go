package command

import (
	"context"
	"errors"
	"slices"

	"cubecrafter/app/adapter/discord"
	"cubecrafter/app/domain/puzzle"
	"cubecrafter/app/endpoints"
	"cubecrafter/app/endpoints/embed"
	"cubecrafter/app/usecase"
)

// maxScrambleLength is the most characters of a scramble the Scrambler takes.
const maxScrambleLength = 1000

// solveScramble is /solve: a solution for the user's scramble. Every answer is
// private: only the Scrambler can tell that a scramble has a typo, which is
// after the deferral, and that refusal is for its user alone.
func solveScramble(uc SolveScramble) Command {
	solvable := slices.DeleteFunc(puzzle.All(), func(p puzzle.Puzzle) bool { return !p.HasSolver() })
	puzzleOpt := puzzleOptionOf("Choose the puzzle type", solvable)
	puzzleOpt.Required = true
	return Command{
		Definition: discord.ApplicationCommandRequest{
			Name:        "solve",
			Description: "Get a solution for a scramble",
			Type:        discord.CommandChatInput,
			Options: []discord.CommandOptionRequest{
				puzzleOpt,
				{
					Type:        discord.OptionString,
					Name:        "scramble",
					Description: "The scramble to solve, such as R U2 F'",
					Required:    true,
					MaxLength:   maxScrambleLength,
				},
			},
		},
		Handler: func(ctx context.Context, in *discord.Interaction) (*discord.InteractionCallbackRequest, error) {
			p, err := puzzleFrom(in)
			if err != nil {
				return nil, err
			}
			scramble, ok, err := in.Data.StringOption("scramble")
			if err != nil {
				return nil, err
			}
			if !ok {
				return nil, errors.New("command: the required scramble option is missing")
			}

			if err := endpoints.DeferPrivate(ctx); err != nil {
				return nil, err
			}
			res, err := uc.Execute(ctx, p, scramble)
			if refused, ok := errors.AsType[*usecase.MovesError](err); ok {
				return ephemeralReply(refused.Detail), nil
			}
			switch {
			case errors.Is(err, usecase.ErrScramblerUnavailable):
				return ephemeralReply(embed.SolutionFailed), err
			case err != nil:
				return nil, err
			}
			return embedReply(embed.Solution(p, res.Scramble, res.Solution)), nil
		},
	}
}
