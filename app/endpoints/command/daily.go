package command

import (
	"context"
	"errors"

	"cubecrafter/app/adapter/discord"
	"cubecrafter/app/endpoints"
	"cubecrafter/app/endpoints/component"
	"cubecrafter/app/endpoints/embed"
	"cubecrafter/app/endpoints/session"
	"cubecrafter/app/usecase"
)

// dailyImageFile is the name of the picture uploaded with /daily.
const dailyImageFile = "daily_rubiks_cube.png"

// daily is /daily: today's daily challenge, its scramble and picture with a
// timer whose Confirm enters the solve. Every reply is seen only by the user
// who used it. It only reads the database and prepares the picture, so it
// answers at once: a deferral would make the timer public, since an answer
// after one keeps the deferral's visibility.
func daily(uc StartDaily, prepareImage ImagePreparer, timers *session.Store) Command {
	return Command{
		Definition: discord.ApplicationCommandRequest{
			Name:        "daily",
			Description: "Start your daily scramble section",
			Type:        discord.CommandChatInput,
		},
		Handler: func(ctx context.Context, in *discord.Interaction) (*discord.InteractionCallbackRequest, error) {
			res, err := uc.Execute(ctx, in.User.ID)
			switch {
			case errors.Is(err, usecase.ErrNoDailyScramble):
				return ephemeralReply(embed.DailyNotGenerated), nil
			case err != nil:
				return nil, err
			case res.Entered:
				return ephemeralReply(embed.DailyAlreadyDone(res.Entry.Attempt)), nil
			}
			d := res.Daily
			// Before the timer, so a picture that fails leaves no timer behind.
			img, err := prepareImage(d.Image)
			if err != nil {
				return nil, err
			}
			t := newTimer(timers, in, d.Puzzle, d.Date)
			if res.OfferReminder {
				// A follow-up's visibility is its own, so it is set here too.
				endpoints.FollowUp(ctx, discord.MessageRequest{
					Content:    embed.DailyReminderOffer,
					Components: component.RemindMeButton(),
					Flags:      discord.MessageFlagEphemeral,
				})
			}
			return &discord.InteractionCallbackRequest{
				Type: discord.CallbackChannelMessage,
				Data: &discord.MessageRequest{
					Content:    embed.StopwatchPrompt,
					Embeds:     []discord.EmbedRequest{embed.Scramble(d.Puzzle, d.Scramble, dailyImageFile)},
					Files:      []discord.File{{Name: dailyImageFile, Data: img}},
					Components: component.TimerButtons(t),
					Flags:      discord.MessageFlagEphemeral,
				},
			}, nil
		},
	}
}
