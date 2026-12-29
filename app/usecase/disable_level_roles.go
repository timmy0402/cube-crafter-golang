package usecase

import (
	"context"
	"errors"
	"maps"
	"slices"
	"sync"

	"cubecrafter/app/domain/level"
)

// DisableLevelRoles turns level roles off in a server and deletes the roles
// (/level_roles off).
type DisableLevelRoles struct {
	repo  LevelRoleRepo
	roles LevelRoleManager
	setup sync.Locker
}

// NewDisableLevelRoles returns the use case. setup is the one
// EnableLevelRoles holds.
func NewDisableLevelRoles(repo LevelRoleRepo, roles LevelRoleManager, setup sync.Locker) *DisableLevelRoles {
	return &DisableLevelRoles{repo: repo, roles: roles, setup: setup}
}

// DisableLevelRolesResult says what was turned off.
type DisableLevelRolesResult struct {
	WasOn   bool
	Deleted int // roles deleted now, without those an admin had deleted before
	// Left are the levels whose role the bot may not delete, slowest first.
	// The server still has those roles, but the bot no longer gives them.
	Left []level.Level
}

// Execute deletes each role and forgets it, one after the other, so a run that
// fails or is cut short is finished by running it again. A role the bot may
// not delete is forgotten too: level roles are off afterwards either way, and
// nothing is kept about the server's members.
func (uc *DisableLevelRoles) Execute(ctx context.Context, guildID int64) (DisableLevelRolesResult, error) {
	uc.setup.Lock()
	defer uc.setup.Unlock()

	var res DisableLevelRolesResult
	stored, err := uc.repo.GetLevelRoles(ctx, guildID)
	if err != nil {
		return res, err
	}
	if len(stored) == 0 {
		// A run cut short at its very end can have left these.
		return res, uc.repo.DeleteLevelRoleMembers(ctx, guildID)
	}
	res.WasOn = true
	guild, err := uc.roles.GuildRoles(ctx, guildID)
	if err != nil {
		return res, err
	}

	for _, l := range slices.Backward(slices.Sorted(maps.Keys(stored))) {
		below, exists := guild.Below[stored[l]]
		if exists {
			err := ErrMissingPermission
			if guild.CanManage && below {
				err = uc.roles.DeleteRole(ctx, guildID, stored[l])
			}
			switch {
			case err == nil:
				res.Deleted++
			case errors.Is(err, ErrMissingPermission):
				res.Left = append(res.Left, l)
			case !errors.Is(err, ErrUnknownRole): // deleted since the list
				return res, err
			}
		}
		if err := uc.repo.DeleteLevelRole(ctx, guildID, stored[l]); err != nil {
			return res, err
		}
	}
	// Last: nothing is stored about a member of a server without roles.
	return res, uc.repo.DeleteLevelRoleMembers(ctx, guildID)
}
