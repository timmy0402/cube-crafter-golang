// Package levelrole connects the level role use cases to Discord and to the
// handlers: it names the roles, works out what the bot may do with a server's
// roles, and runs the check after a reply.
package levelrole

import (
	"cmp"
	"context"
	"slices"

	"cubecrafter/app/adapter/discord"
	"cubecrafter/app/domain/level"
	"cubecrafter/app/endpoints/embed"
	"cubecrafter/app/usecase"
)

// RoleService makes the calls about a server's roles. *discord.Service
// satisfies it.
type RoleService interface {
	GuildRoles(ctx context.Context, guildID int64) ([]discord.Role, error)
	GuildMember(ctx context.Context, guildID, userID int64) (usecase.GuildMember, error)
	CreateRole(ctx context.Context, guildID int64, name string) (int64, error)
	DeleteRole(ctx context.Context, guildID, roleID int64) error
}

// Manager is the usecase.LevelRoleManager for Discord.
type Manager struct {
	Service RoleService
	// BotID returns the bot's own user ID. It is only called while a command
	// runs, when the gateway knows it.
	BotID func() int64
}

var _ usecase.LevelRoleManager = Manager{}

// CreateLevelRole creates the role for l, named after it.
func (m Manager) CreateLevelRole(ctx context.Context, guildID int64, l level.Level) (int64, error) {
	return m.Service.CreateRole(ctx, guildID, embed.LevelRoleName(l))
}

// DeleteRole deletes a role.
func (m Manager) DeleteRole(ctx context.Context, guildID, roleID int64) error {
	return m.Service.DeleteRole(ctx, guildID, roleID)
}

// GuildRoles returns the server's roles, and works out from the bot's own what
// it may do with them. The bot has the permissions of @everyone and of each of
// its roles together.
func (m Manager) GuildRoles(ctx context.Context, guildID int64) (usecase.GuildRoles, error) {
	roles, err := m.Service.GuildRoles(ctx, guildID)
	if err != nil {
		return usecase.GuildRoles{}, err
	}
	bot, err := m.Service.GuildMember(ctx, guildID, m.BotID())
	if err != nil {
		return usecase.GuildRoles{}, err
	}

	highest := discord.Role{ID: guildID} // @everyone, which has the guild's ID and the lowest position
	var can discord.Permissions
	for _, r := range roles {
		if r.ID != guildID && !slices.Contains(bot.RoleIDs, r.ID) {
			continue
		}
		can |= r.Permissions
		if above(r, highest) {
			highest = r
		}
	}
	below := make(map[int64]bool, len(roles))
	for _, r := range roles {
		below[r.ID] = above(highest, r)
	}
	return usecase.GuildRoles{
		CanManage: can.Has(discord.PermissionManageRoles) || can.Has(discord.PermissionAdministrator),
		Below:     below,
	}, nil
}

// above reports whether a is higher than b in the server's list of roles.
// Discord sorts roles with the same position by ID, the older one first.
func above(a, b discord.Role) bool {
	return cmp.Or(cmp.Compare(a.Position, b.Position), cmp.Compare(b.ID, a.ID)) > 0
}
