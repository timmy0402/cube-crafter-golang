package command

import (
	"context"
	"errors"

	"cubecrafter/app/adapter/discord"
	"cubecrafter/app/endpoints"
	"cubecrafter/app/endpoints/embed"
	"cubecrafter/app/usecase"
)

// manageLevelRoles is /level_roles: an admin turns the roles for the 3x3 levels on
// or off in their server. Discord only offers it to members who may manage
// roles, so nobody gets the bot to create or delete a role that they couldn't
// themselves. Only the admin sees the replies.
func manageLevelRoles(enable EnableLevelRoles, disable DisableLevelRoles) Command {
	return Command{
		Definition: discord.ApplicationCommandRequest{
			Name:                     "level_roles",
			Description:              "Give members a role for their 3x3 level",
			Type:                     discord.CommandChatInput,
			DefaultMemberPermissions: discord.PermissionManageRoles,
			Options: []discord.CommandOptionRequest{
				{Type: discord.OptionSubCommand, Name: "on", Description: "Create a role for each level, from sub-60 to sub-5, or the ones that are missing"},
				{Type: discord.OptionSubCommand, Name: "off", Description: "Stop giving level roles and delete the roles I created"},
			},
		},
		Subcommands: map[string]endpoints.Handler{
			"on": inServer(func(ctx context.Context, guildID int64) (string, error) {
				res, err := enable.Execute(ctx, guildID)
				switch {
				case errors.Is(err, usecase.ErrMissingPermission):
					return embed.LevelRolesNoPermission, nil
				case errors.Is(err, usecase.ErrTooManyRoles):
					return embed.LevelRolesFull(res.Created), nil
				case err != nil:
					return "", err
				}
				return embed.LevelRolesOn(res.Created, res.TooHigh), nil
			}),
			"off": inServer(func(ctx context.Context, guildID int64) (string, error) {
				res, err := disable.Execute(ctx, guildID)
				switch {
				case err != nil:
					return "", err
				case !res.WasOn:
					return embed.LevelRolesAlreadyOff, nil
				}
				return embed.LevelRolesOff(res.Deleted, res.Left), nil
			}),
		},
	}
}

// inServer is the handler of a command that only works in a server and takes a
// while: do answers it with a line of text, which only the user sees.
func inServer(do func(ctx context.Context, guildID int64) (string, error)) endpoints.Handler {
	return func(ctx context.Context, in *discord.Interaction) (*discord.InteractionCallbackRequest, error) {
		if in.GuildID == 0 {
			return ephemeralReply(embed.GuildOnly), nil
		}
		// Up to 13 roles, one call each.
		if err := endpoints.DeferPrivate(ctx); err != nil {
			return nil, err
		}
		text, err := do(ctx, in.GuildID)
		if err != nil {
			return nil, err
		}
		return ephemeralReply(text), nil
	}
}
