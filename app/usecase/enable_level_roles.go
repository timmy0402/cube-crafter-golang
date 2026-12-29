package usecase

import (
	"context"
	"errors"
	"slices"
	"sync"

	"cubecrafter/app/domain/level"
)

// EnableLevelRoles turns level roles on in a server, or repairs them: it
// creates the role of every 3x3 level that has none (/level_roles on).
type EnableLevelRoles struct {
	repo  LevelRoleRepo
	roles LevelRoleManager
	setup sync.Locker
	ready func(guildID int64)
}

// NewEnableLevelRoles returns the use case. setup is held for the whole of
// every Execute, so two admins can't create two sets of roles; share it with
// DisableLevelRoles. ready is called with each server that was set up:
// SyncLevelRoles.Resume.
func NewEnableLevelRoles(repo LevelRoleRepo, roles LevelRoleManager, setup sync.Locker, ready func(guildID int64)) *EnableLevelRoles {
	return &EnableLevelRoles{repo: repo, roles: roles, setup: setup, ready: ready}
}

// EnableLevelRolesResult says what was set up.
type EnableLevelRolesResult struct {
	Created int // roles created now; the other levels had theirs already
	// TooHigh are the levels whose role isn't below the bot's highest, slowest
	// first: the bot can't give those until an admin moves them.
	TooHigh []level.Level
}

// Execute creates the missing roles, storing each one before the next, so a
// run that fails or is cut short is finished by running it again; Created
// counts the roles created until then. It creates nothing, and returns
// ErrMissingPermission, when the bot may not manage roles, and stops with
// ErrTooManyRoles when the server is full.
func (uc *EnableLevelRoles) Execute(ctx context.Context, guildID int64) (EnableLevelRolesResult, error) {
	uc.setup.Lock()
	defer uc.setup.Unlock()

	var res EnableLevelRolesResult
	stored, err := uc.repo.GetLevelRoles(ctx, guildID)
	if err != nil {
		return res, err
	}
	guild, err := uc.roles.GuildRoles(ctx, guildID)
	if err != nil {
		return res, err
	}
	if !guild.CanManage {
		return res, ErrMissingPermission
	}

	// Fastest first, so the roles are listed in order if Discord puts each new
	// one below the last.
	for _, l := range slices.Backward(level.All()) {
		if _, exists := guild.Below[stored[l]]; exists {
			continue
		}
		id, err := uc.roles.CreateLevelRole(ctx, guildID, l)
		if err != nil {
			return res, err
		}
		if err := uc.repo.UpsertLevelRole(ctx, guildID, l, id); err != nil {
			// Nothing would know the role, so the next run would create it
			// twice.
			return res, errors.Join(err, uc.roles.DeleteRole(ctx, guildID, id))
		}
		stored[l] = id
		res.Created++
	}

	if res.Created > 0 {
		// Where the new roles went.
		if guild, err = uc.roles.GuildRoles(ctx, guildID); err != nil {
			return res, err
		}
	}
	for _, l := range level.All() {
		if !guild.Below[stored[l]] {
			res.TooHigh = append(res.TooHigh, l)
		}
	}
	uc.ready(guildID)
	return res, nil
}
