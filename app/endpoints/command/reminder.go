package command

import (
	"context"

	"cubecrafter/app/adapter/discord"
	"cubecrafter/app/endpoints"
	"cubecrafter/app/endpoints/component"
	"cubecrafter/app/endpoints/embed"
)

// dailyReminder is /reminder: set, show or turn off the daily reminder DM.
// Every reply is seen only by the user who used it, and none defers, since
// each only reads or writes one row. Setting it goes on in the time zone menu
// and its forms (component/reminder.go).
func dailyReminder(show ShowReminder, disable DisableReminder) Command {
	return Command{
		Definition: discord.ApplicationCommandRequest{
			Name:        "reminder",
			Description: "Manage your daily reminder DM",
			Type:        discord.CommandChatInput,
			Options: []discord.CommandOptionRequest{
				{Type: discord.OptionSubCommand, Name: "set", Description: "Set or update your daily reminder time and timezone"},
				{Type: discord.OptionSubCommand, Name: "disable", Description: "Turn off your daily reminder"},
				{Type: discord.OptionSubCommand, Name: "show", Description: "Show your current reminder settings"},
			},
		},
		Subcommands: map[string]endpoints.Handler{
			"set": func(context.Context, *discord.Interaction) (*discord.InteractionCallbackRequest, error) {
				return component.TimezonePicker(), nil
			},
			"show": func(ctx context.Context, in *discord.Interaction) (*discord.InteractionCallbackRequest, error) {
				r, ok, err := show.Execute(ctx, in.User.ID)
				switch {
				case err != nil:
					return ephemeralReply(embed.ReminderFetchFailed), err
				case !ok:
					return ephemeralReply(embed.NoReminder), nil
				}
				return ephemeralReply(embed.ReminderSettings(r)), nil
			},
			"disable": func(ctx context.Context, in *discord.Interaction) (*discord.InteractionCallbackRequest, error) {
				found, err := disable.Execute(ctx, in.User.ID)
				switch {
				case err != nil:
					return ephemeralReply(embed.ReminderDisableFailed), err
				case !found:
					return ephemeralReply(embed.NoReminderToDisable), nil
				}
				return ephemeralReply(embed.ReminderDisabled), nil
			},
		},
	}
}
