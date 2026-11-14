package postgres

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
)

// GetUser returns the user with this Discord ID. ok is false if there is none.
func (c *Client) GetUser(ctx context.Context, discordID int64) (u User, ok bool, err error) {
	query := `
		SELECT user_id, discord_id, username, join_date
		FROM users
		WHERE discord_id = $1`
	rows, err := c.db.Query(ctx, query, discordID)
	if err != nil {
		return User{}, false, fmt.Errorf("postgres: get user: %w", err)
	}
	u, err = pgx.CollectOneRow(rows, pgx.RowToStructByName[User])
	if errors.Is(err, pgx.ErrNoRows) {
		return User{}, false, nil
	}
	if err != nil {
		return User{}, false, fmt.Errorf("postgres: get user: %w", err)
	}
	return u, true, nil
}

// GetUsersByDiscordIDs returns the users with these Discord IDs, keyed by
// Discord ID. IDs with no user are left out.
func (c *Client) GetUsersByDiscordIDs(ctx context.Context, discordIDs []int64) (map[int64]User, error) {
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
	byID := make(map[int64]User, len(users))
	for _, u := range users {
		byID[u.DiscordID] = u
	}
	return byID, nil
}

// EnsureUser creates the user, or updates the name of an existing one, and
// returns the row. It is one statement, so two first-time commands from the
// same user can't race into a unique violation.
func (c *Client) EnsureUser(ctx context.Context, discordID int64, username string) (User, error) {
	query := `
		INSERT INTO users (discord_id, username)
		VALUES ($1, $2)
		ON CONFLICT (discord_id) DO UPDATE SET username = EXCLUDED.username
		RETURNING user_id, discord_id, username, join_date`
	rows, err := c.db.Query(ctx, query, discordID, username)
	if err != nil {
		return User{}, fmt.Errorf("postgres: ensure user: %w", err)
	}
	u, err := pgx.CollectOneRow(rows, pgx.RowToStructByName[User])
	if err != nil {
		return User{}, fmt.Errorf("postgres: ensure user: %w", err)
	}
	return u, nil
}
