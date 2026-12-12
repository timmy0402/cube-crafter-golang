package postgres

import (
	"context"
	"fmt"

	"cubecrafter/app/domain/challenge"
	"cubecrafter/app/domain/civil"
)

// GetDailyScramble returns the challenge for day d. ok is false if it hasn't
// been generated.
func (c *Client) GetDailyScramble(ctx context.Context, d civil.Date) (challenge.Daily, bool, error) {
	query := `
		SELECT scramble_id, scramble_date, puzzle_type, scramble_text, image
		FROM daily_scrambles
		WHERE scramble_date = $1`
	rows, err := c.db.Query(ctx, query, toPGDate(d))
	if err != nil {
		return challenge.Daily{}, false, fmt.Errorf("postgres: get daily scramble %s: %w", d, err)
	}
	row, ok, err := collectOne[DailyScramble](rows)
	if err != nil || !ok {
		if err != nil {
			err = fmt.Errorf("postgres: get daily scramble %s: %w", d, err)
		}
		return challenge.Daily{}, false, err
	}
	daily, err := row.toDomain()
	if err != nil {
		return challenge.Daily{}, false, fmt.Errorf("postgres: get daily scramble %s: %w", d, err)
	}
	return daily, true, nil
}

// InsertDailyScramble stores the challenge for its day. If that day already has
// one, it changes nothing and inserted is false, so generating a day twice,
// such as the backfill at boot racing the midnight job, is harmless.
func (c *Client) InsertDailyScramble(ctx context.Context, daily challenge.Daily) (inserted bool, err error) {
	if daily.Puzzle.Key() == "" {
		return false, fmt.Errorf("postgres: insert daily scramble %s: invalid puzzle %v", daily.Date, daily.Puzzle)
	}
	query := `
		INSERT INTO daily_scrambles (scramble_date, puzzle_type, scramble_text, image)
		VALUES ($1, $2, $3, $4)
		ON CONFLICT (scramble_date) DO NOTHING`
	tag, err := c.db.Exec(ctx, query, toPGDate(daily.Date), daily.Puzzle.Key(), daily.Scramble, daily.Image)
	if err != nil {
		return false, fmt.Errorf("postgres: insert daily scramble %s: %w", daily.Date, err)
	}
	return tag.RowsAffected() == 1, nil
}
