package command

import (
	"context"
	"errors"
	"fmt"

	"cubecrafter/app/adapter/discord"
	"cubecrafter/app/endpoints"
	"cubecrafter/app/endpoints/embed"
	"cubecrafter/app/usecase"
)

// The most characters /check takes, which are the Scrambler's own limits.
const (
	maxCheckScramble = 1000
	maxCheckSolution = 5000
)

// check is /check: whether the user's solution solves a scramble. Only the
// Scrambler can tell a typo in the moves, which it does after the deferral, so
// the deferral is private and every answer with it.
func check(uc CheckSolution) Command {
	puzzleOpt := puzzleOption("Choose the puzzle")
	puzzleOpt.Required = true
	return Command{
		Definition: discord.ApplicationCommandRequest{
			Name:        "check",
			Description: "Check whether your solution solves a scramble",
			Type:        discord.CommandChatInput,
			Options: []discord.CommandOptionRequest{
				puzzleOpt,
				{
					Type:        discord.OptionString,
					Name:        "scramble",
					Description: "The scramble, such as R U2 F'",
					Required:    true,
					MaxLength:   maxCheckScramble,
				},
				{
					Type:        discord.OptionString,
					Name:        "solution",
					Description: "The moves you did after it, such as F U2 R'",
					Required:    true,
					MaxLength:   maxCheckSolution,
				},
			},
		},
		Handler: func(ctx context.Context, in *discord.Interaction) (*discord.InteractionCallbackRequest, error) {
			p, err := puzzleFrom(in)
			if err != nil {
				return nil, err
			}
			scramble, err := checkMoves(in, "scramble")
			if err != nil {
				return nil, err
			}
			solution, err := checkMoves(in, "solution")
			if err != nil {
				return nil, err
			}

			if err := endpoints.DeferPrivate(ctx); err != nil {
				return nil, err
			}
			solved, err := uc.Execute(ctx, usecase.CheckSolutionInput{Puzzle: p, Scramble: scramble, Solution: solution})
			if refused, ok := errors.AsType[*usecase.MovesError](err); ok {
				return ephemeralReply(embed.CheckRefused(refused.Detail)), nil
			}
			switch {
			case errors.Is(err, usecase.ErrScramblerUnavailable):
				return ephemeralReply(embed.CheckFailed), err
			case err != nil:
				return nil, err
			}
			return embedReply(embed.Checked(p, scramble, solved)), nil
		},
	}
}

// checkMoves returns the moves the user gave in the required option called
// name.
func checkMoves(in *discord.Interaction, name string) (string, error) {
	moves, ok, err := in.Data.StringOption(name)
	if err != nil {
		return "", err
	}
	if !ok {
		return "", fmt.Errorf("command: the required %s option is missing", name)
	}
	return moves, nil
}
