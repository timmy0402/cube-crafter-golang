package postgres

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"

	"cubecrafter/app/domain/level"
)

// GetLevelRoles returns the ID of the role the server gives for each 3x3
// level. It is empty for a server with level roles off.
func (c *Client) GetLevelRoles(ctx context.Context, guildID int64) (map[level.Level]int64, error) {
	query := `
		SELECT guild_id, level, role_id
		FROM level_roles
		WHERE guild_id = $1`
	rows, err := c.db.Query(ctx, query, guildID)
	if err != nil {
		return nil, fmt.Errorf("postgres: get level roles: %w", err)
	}
	found, err := pgx.CollectRows(rows, pgx.RowToStructByName[LevelRole])
	if err != nil {
		return nil, fmt.Errorf("postgres: get level roles: %w", err)
	}
	roles := make(map[level.Level]int64, len(found))
	for _, r := range found {
		roles[level.Level(r.Level)] = r.RoleID
	}
	return roles, nil
}

// UpsertLevelRole stores the role the server gives for level l, replacing the
// one it had.
func (c *Client) UpsertLevelRole(ctx context.Context, guildID int64, l level.Level, roleID int64) error {
	query := `
		INSERT INTO level_roles (guild_id, level, role_id)
		VALUES ($1, $2, $3)
		ON CONFLICT (guild_id, level) DO UPDATE SET role_id = EXCLUDED.role_id`
	if _, err := c.db.Exec(ctx, query, guildID, int(l), roleID); err != nil {
		return fmt.Errorf("postgres: upsert level role %d: %w", l, err)
	}
	return nil
}

// DeleteLevelRole forgets a level role of the server. It does nothing if the
// role isn't one.
func (c *Client) DeleteLevelRole(ctx context.Context, guildID, roleID int64) error {
	query := `
		DELETE FROM level_roles
		WHERE guild_id = $1 AND role_id = $2`
	if _, err := c.db.Exec(ctx, query, guildID, roleID); err != nil {
		return fmt.Errorf("postgres: delete level role: %w", err)
	}
	return nil
}
