package postgres

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"cubecrafter/app/domain/level"
	"cubecrafter/app/usecase"
)

// levelRoleStateRow is one server with level roles on, as the level role check
// needs it for one user.
type levelRoleStateRow struct {
	UserID     int64      `db:"user_id"`
	BestAo12CS *int       `db:"best_ao12_cs"`
	GuildID    int64      `db:"guild_id"`
	Levels     []int16    `db:"levels"`
	RoleIDs    []int64    `db:"role_ids"` // the role of each of Levels
	GivenRole  *int64     `db:"given_role"`
	CheckedAt  *time.Time `db:"checked_at"` // NULL if the user was never checked there
	Unfinished bool       `db:"unfinished"`
}

func (r levelRoleStateRow) toServer() usecase.LevelRoleServer {
	s := usecase.LevelRoleServer{GuildID: r.GuildID, Roles: make(map[level.Level]int64, len(r.Levels)), Unfinished: r.Unfinished}
	for i, l := range r.Levels {
		s.Roles[level.Level(l)] = r.RoleIDs[i]
	}
	if r.GivenRole != nil {
		s.Given = *r.GivenRole
	}
	if r.CheckedAt != nil {
		s.Checked = *r.CheckedAt
	}
	return s
}

// GetLevelRoleState returns the user's best Ao12 of the puzzle with levels,
// and every server with level roles on, with what is stored about the user
// there. It has no servers for a user with no row.
func (c *Client) GetLevelRoleState(ctx context.Context, discordID int64) (usecase.LevelRoleState, error) {
	query := `
		SELECT u.user_id, s.best_ao12_cs, r.guild_id,
		       array_agg(r.level ORDER BY r.level) AS levels,
		       array_agg(r.role_id ORDER BY r.level) AS role_ids,
		       m.role_id AS given_role, m.checked_at, COALESCE(m.unfinished, false) AS unfinished
		FROM users u
		CROSS JOIN level_roles r
		LEFT JOIN user_stats s ON s.user_id = u.user_id AND s.puzzle_type = $2
		LEFT JOIN level_role_members m ON m.user_id = u.user_id AND m.guild_id = r.guild_id
		WHERE u.discord_id = $1
		GROUP BY u.user_id, s.best_ao12_cs, r.guild_id, m.role_id, m.checked_at, m.unfinished
		ORDER BY r.guild_id`
	rows, err := c.db.Query(ctx, query, discordID, level.Puzzle.Key())
	if err != nil {
		return usecase.LevelRoleState{}, fmt.Errorf("postgres: get level role state: %w", err)
	}
	found, err := pgx.CollectRows(rows, pgx.RowToStructByName[levelRoleStateRow])
	if err != nil {
		return usecase.LevelRoleState{}, fmt.Errorf("postgres: get level role state: %w", err)
	}
	var state usecase.LevelRoleState
	for _, r := range found {
		state.UserID, state.Ao12 = r.UserID, fromNullCS(r.BestAo12CS)
		state.Servers = append(state.Servers, r.toServer())
	}
	return state, nil
}

// UpsertLevelRoleMember stores the level role the user was given in a server,
// or, with roleID 0, that they weren't in it at that time. A change of their
// roles there is finished with that. It stores nothing for a server that has
// turned level roles off since.
func (c *Client) UpsertLevelRoleMember(ctx context.Context, userID, guildID, roleID int64, at time.Time) error {
	query := `
		INSERT INTO level_role_members (user_id, guild_id, role_id, checked_at)
		SELECT $1, $2, NULLIF($3::bigint, 0), $4
		WHERE EXISTS (SELECT 1 FROM level_roles WHERE guild_id = $2)
		ON CONFLICT (user_id, guild_id) DO UPDATE SET
			role_id    = EXCLUDED.role_id,
			checked_at = EXCLUDED.checked_at,
			unfinished = false`
	if _, err := c.db.Exec(ctx, query, userID, guildID, roleID, at); err != nil {
		return fmt.Errorf("postgres: upsert level role member: %w", err)
	}
	return nil
}

// MarkLevelRoleMemberUnfinished stores that the user's level roles in a server
// are about to change, and keeps the role stored for them, if any. Like
// UpsertLevelRoleMember, it stores nothing for a server with level roles off.
func (c *Client) MarkLevelRoleMemberUnfinished(ctx context.Context, userID, guildID int64, at time.Time) error {
	query := `
		INSERT INTO level_role_members (user_id, guild_id, checked_at, unfinished)
		SELECT $1, $2, $3, true
		WHERE EXISTS (SELECT 1 FROM level_roles WHERE guild_id = $2)
		ON CONFLICT (user_id, guild_id) DO UPDATE SET unfinished = true`
	if _, err := c.db.Exec(ctx, query, userID, guildID, at); err != nil {
		return fmt.Errorf("postgres: mark level role member unfinished: %w", err)
	}
	return nil
}

// DeleteLevelRoleMember forgets what is stored about the user in a server.
func (c *Client) DeleteLevelRoleMember(ctx context.Context, userID, guildID int64) error {
	query := `
		DELETE FROM level_role_members
		WHERE user_id = $1 AND guild_id = $2`
	if _, err := c.db.Exec(ctx, query, userID, guildID); err != nil {
		return fmt.Errorf("postgres: delete level role member: %w", err)
	}
	return nil
}

// DeleteLevelRoleMembers forgets every user of a server.
func (c *Client) DeleteLevelRoleMembers(ctx context.Context, guildID int64) error {
	query := `
		DELETE FROM level_role_members
		WHERE guild_id = $1`
	if _, err := c.db.Exec(ctx, query, guildID); err != nil {
		return fmt.Errorf("postgres: delete level role members: %w", err)
	}
	return nil
}
