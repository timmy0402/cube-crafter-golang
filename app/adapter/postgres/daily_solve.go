package postgres

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"

	"cubecrafter/app/domain/challenge"
	"cubecrafter/app/domain/civil"
	"cubecrafter/app/domain/level"
	"cubecrafter/app/domain/solve"
)

// GetDailySolve returns the user's entry for day d. ok is false if they
// haven't entered.
func (c *Client) GetDailySolve(ctx context.Context, userID int64, d civil.Date) (challenge.Entry, bool, error) {
	query := `
		SELECT solve_id, user_id, raw_cs, penalty, solve_date
		FROM daily_solves
		WHERE user_id = $1 AND solve_date = $2`
	rows, err := c.db.Query(ctx, query, userID, toPGDate(d))
	if err != nil {
		return challenge.Entry{}, false, fmt.Errorf("postgres: get daily solve: %w", err)
	}
	row, ok, err := collectOne[DailySolve](rows)
	if err != nil || !ok {
		if err != nil {
			err = fmt.Errorf("postgres: get daily solve: %w", err)
		}
		return challenge.Entry{}, false, err
	}
	entry, err := row.toDomain()
	if err != nil {
		return challenge.Entry{}, false, fmt.Errorf("postgres: get daily solve: %w", err)
	}
	return entry, true, nil
}

// InsertDailySolve records the user's entry for day d. If they already have
// one, it changes nothing and returns challenge.ErrAlreadyEntered.
//
// The conflict is skipped rather than raised: a unique violation would abort
// the surrounding transaction, and every later statement in it would fail.
// This way the caller decides whether to roll back.
func (c *Client) InsertDailySolve(ctx context.Context, userID int64, d civil.Date, a solve.Attempt) error {
	query := `
		INSERT INTO daily_solves (user_id, raw_cs, penalty, solve_date)
		VALUES ($1, $2, $3, $4)
		ON CONFLICT (user_id, solve_date) DO NOTHING`
	tag, err := c.db.Exec(ctx, query, userID, toCS(a.Raw), a.Penalty.String(), toPGDate(d))
	if err != nil {
		return fmt.Errorf("postgres: insert daily solve: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return fmt.Errorf("postgres: insert daily solve %s: %w", d, challenge.ErrAlreadyEntered)
	}
	return nil
}

// standingRow is one row of the leaderboard query.
type standingRow struct {
	Username   string `db:"username"`
	RawCS      int    `db:"raw_cs"`
	Penalty    string `db:"penalty"`
	BestAo12CS *int   `db:"best_ao12_cs"` // for level.Puzzle; NULL without one
}

// Leaderboard returns the entries for day d of the users with these Discord
// IDs, in no particular order: challenge.Rank sorts them. The IDs go as one
// array parameter, so a server's size doesn't change the query. Each standing
// has the user's level, from the best Ao12 stored for level.Puzzle.
func (c *Client) Leaderboard(ctx context.Context, d civil.Date, discordIDs []int64) ([]challenge.Standing, error) {
	query := `
		SELECT u.username, s.raw_cs, s.penalty, st.best_ao12_cs
		FROM daily_solves s
		JOIN users u ON u.user_id = s.user_id
		LEFT JOIN user_stats st ON st.user_id = s.user_id AND st.puzzle_type = $3
		WHERE s.solve_date = $1 AND u.discord_id = ANY($2)`
	rows, err := c.db.Query(ctx, query, toPGDate(d), discordIDs, level.Puzzle.Key())
	if err != nil {
		return nil, fmt.Errorf("postgres: leaderboard %s: %w", d, err)
	}
	found, err := pgx.CollectRows(rows, pgx.RowToStructByName[standingRow])
	if err != nil {
		return nil, fmt.Errorf("postgres: leaderboard %s: %w", d, err)
	}
	standings := make([]challenge.Standing, len(found))
	for i, r := range found {
		a, err := attemptFrom(r.RawCS, r.Penalty)
		if err != nil {
			return nil, fmt.Errorf("postgres: leaderboard %s: %s's entry: %w", d, r.Username, err)
		}
		standings[i] = challenge.Standing{Username: r.Username, Attempt: a, Level: level.Of(fromNullCS(r.BestAo12CS))}
	}
	return standings, nil
}
