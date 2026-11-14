package postgres

import (
	"context"
	"fmt"
)

// LogCommand records one use of a slash command in command_log and adds one to
// its count for the current UTC month in command_track. Both writes are one
// statement, so they can't disagree. This replaces the Python bot's
// trg_IncreaseCommandCount trigger, and writes the month as yyyy-MM.
func (c *Client) LogCommand(ctx context.Context, name string) error {
	query := `
		WITH logged AS (
			INSERT INTO command_log (command_name)
			VALUES ($1)
			RETURNING command_name, used_at
		)
		INSERT INTO command_track (command_name, usage_month, usage_count)
		SELECT command_name, to_char(used_at AT TIME ZONE 'UTC', 'YYYY-MM'), 1
		FROM logged
		ON CONFLICT (command_name, usage_month)
		DO UPDATE SET usage_count = command_track.usage_count + 1`
	_, err := c.db.Exec(ctx, query, name)
	if err != nil {
		return fmt.Errorf("postgres: log command %q: %w", name, err)
	}
	return nil
}
