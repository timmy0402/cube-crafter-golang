package postgres

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"

	"cubecrafter/app/domain/user"
)

// GetUser returns the user with this Discord ID. ok is false if there is none.
func (c *Client) GetUser(ctx context.Context, discordID int64) (u user.User, ok bool, err error) {
	query := `
		SELECT user_id, discord_id, username, join_date
		FROM users
		WHERE discord_id = $1`
	rows, err := c.db.Query(ctx, query, discordID)
	if err != nil {
		return user.User{}, false, fmt.Errorf("postgres: get user: %w", err)
	}
	row, ok, err := collectOne[User](rows)
	if err != nil {
		return user.User{}, false, fmt.Errorf("postgres: get user: %w", err)
	}
	return row.toDomain(), ok, nil
}

// GetUsersByDiscordIDs returns the users with these Discord IDs, keyed by
// Discord ID. IDs with no user are left out.
func (c *Client) GetUsersByDiscordIDs(ctx context.Context, discordIDs []int64) (map[int64]user.User, error) {
	query := `
		SELECT user_id, discord_id, username, join_date
		FROM users
		WHERE discord_id = ANY($1)`
	rows, err := c.db.Query(ctx, query, discordIDs)
	if err != nil {
		return nil, fmt.Errorf("postgres: get users: %w", err)
	}
	users, err := pgx.CollectRows(rows, pgx.RowToStructByName[User])
	if err != nil {
		return nil, fmt.Errorf("postgres: get users: %w", err)
	}
	byID := make(map[int64]user.User, len(users))
	for _, u := range users {
		byID[u.DiscordID] = u.toDomain()
	}
	return byID, nil
}

// EnsureUser creates the user, or updates the name of an existing one, and
// returns it. It is one statement, so two first-time commands from the same
// user can't race into a unique violation. Inside a transaction it also locks
// the user's row until the transaction ends, which makes one user's writes run
// one after the other.
func (c *Client) EnsureUser(ctx context.Context, discordID int64, username string) (user.User, error) {
	query := `
		INSERT INTO users (discord_id, username)
		VALUES ($1, $2)
		ON CONFLICT (discord_id) DO UPDATE SET username = EXCLUDED.username
		RETURNING user_id, discord_id, username, join_date`
	rows, err := c.db.Query(ctx, query, discordID, username)
	if err != nil {
		return user.User{}, fmt.Errorf("postgres: ensure user: %w", err)
	}
	row, err := pgx.CollectOneRow(rows, pgx.RowToStructByName[User])
	if err != nil {
		return user.User{}, fmt.Errorf("postgres: ensure user: %w", err)
	}
	return row.toDomain(), nil
}
