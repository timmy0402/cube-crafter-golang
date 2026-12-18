package command

import (
	"context"

	"cubecrafter/app/adapter/discord"
	"cubecrafter/app/domain/civil"
	"cubecrafter/app/domain/puzzle"
	"cubecrafter/app/endpoints/component"
	"cubecrafter/app/endpoints/embed"
	"cubecrafter/app/endpoints/session"
)

// stopwatch is /stopwatch: a timer for a solve of the chosen puzzle, 3x3 if
// none is chosen. It answers at once, with no deferral.
func stopwatch(timers *session.Store) Command {
	opt := puzzleOption("Optional: Choose your Puzzle: 3x3, 4x4, etc.")
	opt.Name = "arg"
	return Command{
		Definition: discord.ApplicationCommandRequest{
			Name:        "stopwatch",
			Description: "Time your own solve with an interactive timer",
			Type:        discord.CommandChatInput,
			Options:     []discord.CommandOptionRequest{opt},
		},
		Handler: func(_ context.Context, in *discord.Interaction) (*discord.InteractionCallbackRequest, error) {
			p, err := puzzleNamed(in, "arg")
			if err != nil {
				return nil, err
			}
			t := newTimer(timers, in, p, civil.Date{})
			return &discord.InteractionCallbackRequest{
				Type: discord.CallbackChannelMessage,
				Data: &discord.MessageRequest{Content: embed.StopwatchPrompt, Components: component.TimerButtons(t)},
			}, nil
		},
	}
}

// newTimer adds a timer for a solve of p to timers, owned by the user of the
// command in, whose reply will show it. dailyDate is the date of the daily
// challenge the timer is for, or zero for a timer that isn't a daily one.
func newTimer(timers *session.Store, in *discord.Interaction, p puzzle.Puzzle, dailyDate civil.Date) session.Timer {
	return timers.New(session.Timer{
		OwnerID:   in.User.ID,
		Username:  in.User.Username,
		Puzzle:    p,
		DailyDate: dailyDate,
		AppID:     in.ApplicationID,
		Token:     in.Token,
	})
}
