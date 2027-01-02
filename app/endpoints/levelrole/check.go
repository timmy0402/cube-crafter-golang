package levelrole

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"cubecrafter/app/adapter/discord"
	"cubecrafter/app/endpoints"
	"cubecrafter/app/usecase"
)

// SyncLevelRoles gives a user the role of their level. *usecase.SyncLevelRoles
// satisfies it.
type SyncLevelRoles interface {
	Execute(ctx context.Context, in usecase.SyncLevelRolesInput) (usecase.SyncLevelRolesResult, error)
}

// Check runs the level role check for the user of an interaction. A nil *Check
// does nothing.
type Check struct {
	sync SyncLevelRoles
	log  *slog.Logger
}

// NewCheck returns a Check.
func NewCheck(sync SyncLevelRoles, log *slog.Logger) *Check {
	return &Check{sync: sync, log: log}
}

// AfterReply asks the router to run the check once the reply to in has gone
// out, so it never delays or changes the reply. A handler calls it when the
// user's level may have changed, or when they looked at it.
func (c *Check) AfterReply(ctx context.Context, in *discord.Interaction) {
	if c == nil {
		return
	}
	endpoints.AfterReply(ctx, func(ctx context.Context) { c.run(ctx, in) })
}

// run runs the check and logs what it did. The user isn't told of a failure:
// they can't do anything about it.
func (c *Check) run(ctx context.Context, in *discord.Interaction) {
	log := c.log.With("user", in.User.ID)
	start := time.Now()
	res, err := c.sync.Execute(ctx, usecase.SyncLevelRolesInput{
		DiscordID: in.User.ID, GuildID: in.GuildID, RoleIDs: in.MemberRoles,
	})
	if err != nil {
		log.Warn("level roles: check failed", "err", err)
	}
	for _, err := range res.Failed {
		log.Warn("level roles: server failed, the next check tries it again", "err", err)
	}
	switch {
	case errors.Is(res.Halted, usecase.ErrLevelRolesStopped):
		log.Info("level roles: check stopped for shutdown", "left", res.Left)
	case res.Halted != nil:
		log.Warn("level roles: check stopped early, the next one does the rest", "err", res.Halted, "left", res.Left)
	}
	if res.Calls > 0 {
		log.Info("level roles: checked", "updated", res.Updated, "waiting", res.Waiting, "failed", len(res.Failed), "left", res.Left,
			"calls", res.Calls, "took", time.Since(start).Round(time.Millisecond))
	}
}
