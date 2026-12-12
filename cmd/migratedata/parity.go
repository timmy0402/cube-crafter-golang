package main

import (
	"context"
	"encoding/csv"
	"fmt"
	"io"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"

	"cubecrafter/app/adapter/postgres"
	"cubecrafter/app/domain/puzzle"
	"cubecrafter/app/domain/solve"
)

// mismatch is one personal best where the copied user_stats and BestsFrom over
// the copied solve_times disagree.
type mismatch struct {
	UserID   int64
	Puzzle   puzzle.Puzzle
	Best     string         // single, ao5 or ao12
	Stored   *time.Duration // in user_stats; nil if unset
	Computed *time.Duration // from BestsFrom; nil if unset
}

// roundingEdge reports whether the mismatch is the expected one: an average
// 0.01 s apart, where its mean fell on half a centisecond. BestsFrom rounds it
// up; the old float could land on either side before it was stored.
func (m mismatch) roundingEdge() bool {
	if m.Best == "single" || m.Stored == nil || m.Computed == nil {
		return false
	}
	d := *m.Computed - *m.Stored
	return d == solve.Centisecond || d == -solve.Centisecond
}

// parityResult is what parity found.
type parityResult struct {
	Pairs      int // (user, puzzle) pairs compared
	Mismatches []mismatch
}

// queryer is what parity needs from the pool besides the Client.
type queryer interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
}

// parity recomputes every user's bests for every puzzle with solves or stats,
// with solve.BestsFrom over their whole history, and compares them with the
// copied user_stats. It only reads.
func parity(ctx context.Context, db queryer, c *postgres.Client) (parityResult, error) {
	rows, err := db.Query(ctx, `
		SELECT user_id, puzzle_type FROM user_stats
		UNION
		SELECT user_id, puzzle_type FROM solve_times
		ORDER BY user_id, puzzle_type`)
	if err != nil {
		return parityResult{}, fmt.Errorf("parity: list users and puzzles: %w", err)
	}
	type pair struct {
		userID int64
		puzzle string
	}
	var pairs []pair
	var p pair
	if _, err := pgx.ForEachRow(rows, []any{&p.userID, &p.puzzle}, func() error {
		pairs = append(pairs, p)
		return nil
	}); err != nil {
		return parityResult{}, fmt.Errorf("parity: list users and puzzles: %w", err)
	}

	res := parityResult{Pairs: len(pairs)}
	for _, p := range pairs {
		pz, err := puzzle.Parse(p.puzzle)
		if err != nil {
			return res, fmt.Errorf("parity: user %d: %w", p.userID, err)
		}
		history, err := c.AllSolveTimes(ctx, p.userID, pz)
		if err != nil {
			return res, err
		}
		stored, err := c.GetUserStat(ctx, p.userID, pz)
		if err != nil {
			return res, err
		}
		computed := solve.BestsFrom(history)
		for _, b := range []struct {
			name             string
			stored, computed *time.Duration
		}{
			{"single", stored.Single, computed.Single},
			{"ao5", stored.Ao5, computed.Ao5},
			{"ao12", stored.Ao12, computed.Ao12},
		} {
			if !sameBest(b.stored, b.computed) {
				res.Mismatches = append(res.Mismatches, mismatch{p.userID, pz, b.name, b.stored, b.computed})
			}
		}
	}
	return res, nil
}

func sameBest(a, b *time.Duration) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

// summary describes res in a few lines for the terminal.
func (res parityResult) summary() string {
	byBest := map[string]int{}
	edges := 0
	for _, m := range res.Mismatches {
		byBest[m.Best]++
		if m.roundingEdge() {
			edges++
		}
	}
	return fmt.Sprintf("%d user/puzzle pairs compared, %d bests differ (single %d, ao5 %d, ao12 %d), %d of them the 0.01 s rounding edge",
		res.Pairs, len(res.Mismatches), byBest["single"], byBest["ao5"], byBest["ao12"], edges)
}

// writeCSV writes one line per mismatch: times in seconds, an empty cell for
// an unset best, and the difference in centiseconds.
func (res parityResult) writeCSV(w io.Writer) error {
	cw := csv.NewWriter(w)
	if err := cw.Write([]string{"user_id", "puzzle", "best", "stored", "computed", "diff_cs", "note"}); err != nil {
		return err
	}
	for _, m := range res.Mismatches {
		diff, note := "", ""
		if m.Stored != nil && m.Computed != nil {
			diff = strconv.FormatInt(int64((*m.Computed-*m.Stored)/solve.Centisecond), 10)
		}
		if m.roundingEdge() {
			note = "rounding edge"
		}
		if err := cw.Write([]string{strconv.FormatInt(m.UserID, 10), m.Puzzle.Key(), m.Best,
			seconds(m.Stored), seconds(m.Computed), diff, note}); err != nil {
			return err
		}
	}
	cw.Flush()
	return cw.Error()
}

// seconds formats a best as 12.34, or "" when it is unset.
func seconds(d *time.Duration) string {
	if d == nil {
		return ""
	}
	return strconv.FormatFloat(d.Seconds(), 'f', 2, 64)
}
