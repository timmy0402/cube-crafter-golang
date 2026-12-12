package postgres

import (
	"context"
	"fmt"

	"cubecrafter/app/domain/puzzle"
	"cubecrafter/app/domain/solve"
)

// GetUserStat returns the user's personal bests for puzzle p. A user with no
// row yet has no bests: every one is nil.
func (c *Client) GetUserStat(ctx context.Context, userID int64, p puzzle.Puzzle) (solve.PersonalBests, error) {
	query := `
		SELECT stat_id, user_id, puzzle_type, best_single_cs, best_ao5_cs, best_ao12_cs
		FROM user_stats
		WHERE user_id = $1 AND puzzle_type = $2`
	rows, err := c.db.Query(ctx, query, userID, p.Key())
	if err != nil {
		return solve.PersonalBests{}, fmt.Errorf("postgres: get user stat: %w", err)
	}
	row, _, err := collectOne[UserStat](rows)
	if err != nil {
		return solve.PersonalBests{}, fmt.Errorf("postgres: get user stat: %w", err)
	}
	return row.toDomain(), nil
}

// UpsertUserStat writes all three of the user's bests for puzzle p, creating
// the row if needed. A nil best writes NULL, so a best that a deleted solve
// took away is cleared.
func (c *Client) UpsertUserStat(ctx context.Context, userID int64, p puzzle.Puzzle, b solve.PersonalBests) error {
	if p.Key() == "" {
		return fmt.Errorf("postgres: upsert user stat: invalid puzzle %v", p)
	}
	query := `
		INSERT INTO user_stats (user_id, puzzle_type, best_single_cs, best_ao5_cs, best_ao12_cs)
		VALUES ($1, $2, $3, $4, $5)
		ON CONFLICT (user_id, puzzle_type) DO UPDATE SET
			best_single_cs = EXCLUDED.best_single_cs,
			best_ao5_cs    = EXCLUDED.best_ao5_cs,
			best_ao12_cs   = EXCLUDED.best_ao12_cs`
	_, err := c.db.Exec(ctx, query, userID, p.Key(), toNullCS(b.Single), toNullCS(b.Ao5), toNullCS(b.Ao12))
	if err != nil {
		return fmt.Errorf("postgres: upsert user stat: %w", err)
	}
	return nil
}
