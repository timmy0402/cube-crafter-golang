package main

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"iter"
	"log/slog"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"cubecrafter/migrations"
)

// beginner is what copyAll needs from the PostgreSQL pool: a transaction.
type beginner interface {
	Begin(ctx context.Context) (pgx.Tx, error)
}

// copyAll copies every table from src into PostgreSQL in one transaction:
// truncate, copy in key order, move each identity past its maximum, then
// check row counts and each user's raw_cs sums against src. It commits only
// if every check passes, so a failed run leaves PostgreSQL as it was. It
// refuses a database that isn't at the latest migration.
func copyAll(ctx context.Context, db beginner, src source, logger *slog.Logger) error {
	start := time.Now()
	ts := tables()
	err := pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error {
		if err := checkVersion(ctx, tx); err != nil {
			return err
		}
		targets := make([]string, len(ts))
		for i, t := range ts {
			targets[i] = pgx.Identifier{t.target}.Sanitize()
		}
		if _, err := tx.Exec(ctx, "TRUNCATE "+strings.Join(targets, ", ")+" RESTART IDENTITY CASCADE"); err != nil {
			return fmt.Errorf("truncate: %w", err)
		}
		for _, t := range ts {
			if err := copyTable(ctx, tx, src, t, logger); err != nil {
				return err
			}
		}
		return verify(ctx, tx, src, ts)
	})
	if err != nil {
		return err
	}
	logger.Info("copy committed", "took", time.Since(start).Round(time.Millisecond))
	return nil
}

// copyTable streams one table into PostgreSQL with COPY, skipping and logging
// each duplicate, then moves its identity past the largest copied id, so the
// bot's next insert doesn't collide with a copied row.
func copyTable(ctx context.Context, tx pgx.Tx, src source, t table, logger *slog.Logger) error {
	start := time.Now()
	next, stop := iter.Pull2(t.rows(ctx, src))
	defer stop()
	skipped := 0
	n, err := tx.CopyFrom(ctx, pgx.Identifier{t.target}, t.columns, pgx.CopyFromFunc(func() ([]any, error) {
		for {
			row, err, ok := next()
			if !ok {
				return nil, nil
			}
			if isDuplicate(err) {
				skipped++
				logger.Warn("duplicate skipped", "row", err)
				continue
			}
			return row, err
		}
	}))
	if err != nil {
		return fmt.Errorf("copy %s into %s: %w", t.source, t.target, err)
	}
	if t.idColumn != "" {
		query := fmt.Sprintf(
			"SELECT setval(pg_get_serial_sequence($1, $2), COALESCE((SELECT max(%s) FROM %s), 0) + 1, false)",
			pgx.Identifier{t.idColumn}.Sanitize(), pgx.Identifier{t.target}.Sanitize())
		if _, err := tx.Exec(ctx, query, t.target, t.idColumn); err != nil {
			return fmt.Errorf("move %s.%s past its maximum: %w", t.target, t.idColumn, err)
		}
	}
	logger.Info("table copied", "table", t.target, "rows", n, "duplicates skipped", skipped,
		"took", time.Since(start).Round(time.Millisecond))
	return nil
}

// checkVersion fails unless the database is at the latest embedded migration
// and not dirty: copying into an older schema would fail halfway or, worse,
// half succeed.
func checkVersion(ctx context.Context, tx pgx.Tx) error {
	latest, err := latestMigration()
	if err != nil {
		return err
	}
	var version int
	var dirty bool
	err = tx.QueryRow(ctx, "SELECT version, dirty FROM schema_migrations").Scan(&version, &dirty)
	if err != nil {
		return fmt.Errorf("read migration version (run go run ./cmd/migrate up first): %w", err)
	}
	if version != latest || dirty {
		return fmt.Errorf("database is at migration %d (dirty %v), want %d: run go run ./cmd/migrate up", version, dirty, latest)
	}
	return nil
}

// latestMigration returns the highest version among the embedded migrations,
// from file names such as 0008_command_track.up.sql.
func latestMigration() (int, error) {
	entries, err := fs.ReadDir(migrations.FS, ".")
	if err != nil {
		return 0, err
	}
	latest := 0
	for _, e := range entries {
		num, _, ok := strings.Cut(e.Name(), "_")
		if !ok || !strings.HasSuffix(e.Name(), ".up.sql") {
			continue
		}
		v, err := strconv.Atoi(num)
		if err != nil {
			continue
		}
		latest = max(latest, v)
	}
	if latest == 0 {
		return 0, errors.New("no embedded migrations")
	}
	return latest, nil
}

// verify compares each copied table's row count with the rows its source
// keeps, and each user's raw_cs sums with the source's own SQL for the same
// transform. The source leaves out the duplicates in SQL, not through the
// copy's trackers, so a tracker that kept the wrong daily entry shows up as a
// sum difference. A wrong daily scramble would not: scrambles are compared by
// count only, so keeping the lowest one rests on the source reading in id
// order.
func verify(ctx context.Context, tx pgx.Tx, src source, ts []table) error {
	var failed []string
	for _, t := range ts {
		want, err := src.Kept(ctx, t.source)
		if err != nil {
			return err
		}
		var got int64
		if err := tx.QueryRow(ctx, "SELECT count(*) FROM "+pgx.Identifier{t.target}.Sanitize()).Scan(&got); err != nil {
			return fmt.Errorf("count %s: %w", t.target, err)
		}
		if got != want {
			failed = append(failed, fmt.Sprintf("%s has %d rows, %s has %d", t.target, got, t.source, want))
		}
	}
	for _, pair := range [][2]string{{"SolveTimes", "solve_times"}, {"DailySolves", "daily_solves"}} {
		want, err := src.RawSums(ctx, pair[0])
		if err != nil {
			return err
		}
		got, err := rawSums(ctx, tx, pair[1])
		if err != nil {
			return err
		}
		if !maps.Equal(got, want) {
			failed = append(failed, sumsDiff(pair[1], got, want))
		}
	}
	if len(failed) > 0 {
		return fmt.Errorf("verify failed, nothing committed:\n  %s", strings.Join(failed, "\n  "))
	}
	return nil
}

// rawSums returns sum(raw_cs) per user_id in a PostgreSQL table.
func rawSums(ctx context.Context, tx pgx.Tx, table string) (map[int64]int64, error) {
	rows, err := tx.Query(ctx, "SELECT user_id, sum(raw_cs) FROM "+pgx.Identifier{table}.Sanitize()+" GROUP BY user_id")
	if err != nil {
		return nil, fmt.Errorf("sum %s: %w", table, err)
	}
	sums := map[int64]int64{}
	var userID, sum int64
	_, err = pgx.ForEachRow(rows, []any{&userID, &sum}, func() error {
		sums[userID] = sum
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("sum %s: %w", table, err)
	}
	return sums, nil
}

// sumsDiff describes how two per-user sums differ, naming at most five users.
func sumsDiff(table string, got, want map[int64]int64) string {
	all := maps.Clone(got) // every user in either map; the values don't matter
	maps.Copy(all, want)
	var diffs []string
	for _, id := range slices.Sorted(maps.Keys(all)) {
		g, gok := got[id]
		w, wok := want[id]
		if g != w || gok != wok {
			diffs = append(diffs, fmt.Sprintf("UserID %d: %d, want %d", id, g, w))
		}
	}
	n, more := len(diffs), ""
	if n > 5 {
		diffs, more = diffs[:5], fmt.Sprintf(" and %d more", n-5)
	}
	return fmt.Sprintf("%s raw_cs sums differ for %d users: %s%s", table, n, strings.Join(diffs, "; "), more)
}
