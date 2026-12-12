package postgres

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"cubecrafter/app/domain/puzzle"
	"cubecrafter/app/domain/solve"
)

// InsertSolveTime records a solve and returns its time_id. The +2 stays in the
// penalty column, never in raw_cs. A zero a.At records the solve at the
// database's now().
func (c *Client) InsertSolveTime(ctx context.Context, userID int64, p puzzle.Puzzle, a solve.Attempt) (int64, error) {
	if p.Key() == "" {
		return 0, fmt.Errorf("postgres: insert solve time: invalid puzzle %v", p)
	}
	var at *time.Time
	if !a.At.IsZero() {
		at = &a.At
	}
	query := `
		INSERT INTO solve_times (user_id, puzzle_type, raw_cs, penalty, solve_at)
		VALUES ($1, $2, $3, $4, COALESCE($5, now()))
		RETURNING time_id`
	var timeID int64
	err := c.db.QueryRow(ctx, query, userID, p.Key(), toCS(a.Raw), a.Penalty.String(), at).Scan(&timeID)
	if err != nil {
		return 0, fmt.Errorf("postgres: insert solve time: %w", err)
	}
	return timeID, nil
}

// RecentSolveTimes returns the user's latest limit solves of puzzle p, newest
// first.
func (c *Client) RecentSolveTimes(ctx context.Context, userID int64, p puzzle.Puzzle, limit int) ([]solve.Attempt, error) {
	return c.solveTimes(ctx, userID, p, &limit)
}

// AllSolveTimes returns every solve of puzzle p by the user, newest first: the
// whole history that personal bests are computed from.
func (c *Client) AllSolveTimes(ctx context.Context, userID int64, p puzzle.Puzzle) ([]solve.Attempt, error) {
	return c.solveTimes(ctx, userID, p, nil)
}

// solveTimes returns the user's solves of p, newest first, at most limit of
// them. A nil limit is no limit: PostgreSQL treats LIMIT NULL as LIMIT ALL.
func (c *Client) solveTimes(ctx context.Context, userID int64, p puzzle.Puzzle, limit *int) ([]solve.Attempt, error) {
	query := `
		SELECT time_id, user_id, puzzle_type, raw_cs, penalty, solve_at
		FROM solve_times
		WHERE user_id = $1 AND puzzle_type = $2
		ORDER BY solve_at DESC, time_id DESC
		LIMIT $3`
	rows, err := c.db.Query(ctx, query, userID, p.Key(), limit)
	if err != nil {
		return nil, fmt.Errorf("postgres: solve times: %w", err)
	}
	solves, err := pgx.CollectRows(rows, pgx.RowToStructByName[SolveTime])
	if err != nil {
		return nil, fmt.Errorf("postgres: solve times: %w", err)
	}
	attempts := make([]solve.Attempt, len(solves))
	for i, r := range solves {
		if attempts[i], _, err = r.toDomain(); err != nil {
			return nil, fmt.Errorf("postgres: solve times: %w", err)
		}
	}
	return attempts, nil
}

// GetSolveTime returns one solve with the user it belongs to and its puzzle.
// ok is false if there is no solve with this time_id.
func (c *Client) GetSolveTime(ctx context.Context, timeID int64) (a solve.Attempt, userID int64, p puzzle.Puzzle, ok bool, err error) {
	query := `
		SELECT time_id, user_id, puzzle_type, raw_cs, penalty, solve_at
		FROM solve_times
		WHERE time_id = $1`
	rows, err := c.db.Query(ctx, query, timeID)
	if err != nil {
		return solve.Attempt{}, 0, 0, false, fmt.Errorf("postgres: get solve time: %w", err)
	}
	row, ok, err := collectOne[SolveTime](rows)
	if err != nil || !ok {
		if err != nil {
			err = fmt.Errorf("postgres: get solve time: %w", err)
		}
		return solve.Attempt{}, 0, 0, false, err
	}
	a, p, err = row.toDomain()
	if err != nil {
		return solve.Attempt{}, 0, 0, false, fmt.Errorf("postgres: get solve time: %w", err)
	}
	return a, row.UserID, p, true, nil
}

// UpdateSolveTime overwrites a solve's time and penalty. Its user, puzzle and
// time solved don't change. It fails if there is no such solve.
func (c *Client) UpdateSolveTime(ctx context.Context, timeID int64, a solve.Attempt) error {
	query := `
		UPDATE solve_times
		SET raw_cs = $2, penalty = $3
		WHERE time_id = $1`
	tag, err := c.db.Exec(ctx, query, timeID, toCS(a.Raw), a.Penalty.String())
	if err != nil {
		return fmt.Errorf("postgres: update solve time %d: %w", timeID, err)
	}
	if tag.RowsAffected() == 0 {
		return fmt.Errorf("postgres: update solve time %d: no such solve", timeID)
	}
	return nil
}

// DeleteSolveTime deletes a solve. It fails if there is no such solve.
func (c *Client) DeleteSolveTime(ctx context.Context, timeID int64) error {
	tag, err := c.db.Exec(ctx, `DELETE FROM solve_times WHERE time_id = $1`, timeID)
	if err != nil {
		return fmt.Errorf("postgres: delete solve time %d: %w", timeID, err)
	}
	if tag.RowsAffected() == 0 {
		return fmt.Errorf("postgres: delete solve time %d: no such solve", timeID)
	}
	return nil
}
