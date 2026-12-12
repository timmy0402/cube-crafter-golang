package main

import (
	"context"
	"database/sql"
	"fmt"
	"iter"

	_ "github.com/microsoft/go-mssqldb" // registers the sqlserver driver
)

// source is the database copied from: Azure SQL in production, an in-memory
// fake in tests. Each table method streams its rows; a read error ends the
// stream.
type source interface {
	Users(ctx context.Context) iter.Seq2[srcUser, error]
	SolveTimes(ctx context.Context) iter.Seq2[srcSolveTime, error]
	UserStats(ctx context.Context) iter.Seq2[srcUserStat, error]
	DailyScrambles(ctx context.Context) iter.Seq2[srcDailyScramble, error]
	DailySolves(ctx context.Context) iter.Seq2[srcDailySolve, error]
	DailyReminders(ctx context.Context) iter.Seq2[srcDailyReminder, error]
	CommandLogs(ctx context.Context) iter.Seq2[srcCommandLog, error]
	CommandTracks(ctx context.Context) iter.Seq2[srcCommandTrack, error]

	// Kept returns the number of rows the copy keeps from a source table:
	// all of them, less the duplicates it skips.
	Kept(ctx context.Context, table string) (int64, error)
	// RawSums returns, per UserID, the sum of the times the copy keeps from
	// SolveTimes or DailySolves, with the +2 taken out: the copy's transform
	// written again in SQL, so copy can check its own result.
	RawSums(ctx context.Context, table string) (map[int64]int64, error)
	// TimeZone returns the server's time zone, which DATETIME values are in.
	TimeZone(ctx context.Context) (string, error)
	// DuelMatches returns the number of DuelMatches rows, which aren't copied.
	// exists is false if there is no such table.
	DuelMatches(ctx context.Context) (n int64, exists bool, err error)
}

// sqlServer reads Azure SQL.
type sqlServer struct {
	db *sql.DB
}

// openSQLServer connects to Azure SQL and pings it.
func openSQLServer(ctx context.Context, connString string) (*sqlServer, error) {
	db, err := sql.Open("sqlserver", connString)
	if err != nil {
		return nil, fmt.Errorf("azure sql: open: %w", err)
	}
	if err := db.PingContext(ctx); err != nil {
		db.Close()
		return nil, fmt.Errorf("azure sql: ping: %w", err)
	}
	return &sqlServer{db: db}, nil
}

func (s *sqlServer) Close() error { return s.db.Close() }

// rows streams query's rows, each read by scan.
func (s *sqlServer) rows[T any](ctx context.Context, query string, scan func(*sql.Rows) (T, error)) iter.Seq2[T, error] {
	return func(yield func(T, error) bool) {
		var zero T
		rows, err := s.db.QueryContext(ctx, query)
		if err != nil {
			yield(zero, fmt.Errorf("azure sql: %w", err))
			return
		}
		defer rows.Close()
		for rows.Next() {
			v, err := scan(rows)
			if err != nil {
				yield(zero, fmt.Errorf("azure sql: scan: %w", err))
				return
			}
			if !yield(v, nil) {
				return
			}
		}
		if err := rows.Err(); err != nil {
			yield(zero, fmt.Errorf("azure sql: %w", err))
		}
	}
}

// DECIMAL columns are cast to text, so they arrive exactly as stored.

func (s *sqlServer) Users(ctx context.Context) iter.Seq2[srcUser, error] {
	return s.rows(ctx, `
		SELECT UserID, DiscordID, Username, JoinDate
		FROM Users ORDER BY UserID`,
		func(r *sql.Rows) (u srcUser, err error) {
			return u, r.Scan(&u.UserID, &u.DiscordID, &u.Username, &u.JoinDate)
		})
}

func (s *sqlServer) SolveTimes(ctx context.Context) iter.Seq2[srcSolveTime, error] {
	return s.rows(ctx, `
		SELECT TimeID, UserID, CAST(SolveTime AS varchar(20)), PuzzleType, SolveAt, SolveStatus
		FROM SolveTimes ORDER BY TimeID`,
		func(r *sql.Rows) (st srcSolveTime, err error) {
			return st, r.Scan(&st.TimeID, &st.UserID, &st.SolveTime, &st.PuzzleType, &st.SolveAt, &st.SolveStatus)
		})
}

func (s *sqlServer) UserStats(ctx context.Context) iter.Seq2[srcUserStat, error] {
	return s.rows(ctx, `
		SELECT StatID, UserID, PuzzleType,
		       CAST(BestSingle AS varchar(20)), CAST(BestAo5 AS varchar(20)), CAST(BestAo12 AS varchar(20))
		FROM UserStats ORDER BY StatID`,
		func(r *sql.Rows) (us srcUserStat, err error) {
			return us, r.Scan(&us.StatID, &us.UserID, &us.PuzzleType, &us.BestSingle, &us.BestAo5, &us.BestAo12)
		})
}

func (s *sqlServer) DailyScrambles(ctx context.Context) iter.Seq2[srcDailyScramble, error] {
	return s.rows(ctx, `
		SELECT ScrambleID, ScrambleText, ScrambleDate, PuzzleType, ImageString
		FROM DailyScramble ORDER BY ScrambleID`,
		func(r *sql.Rows) (ds srcDailyScramble, err error) {
			return ds, r.Scan(&ds.ScrambleID, &ds.ScrambleText, &ds.ScrambleDate, &ds.PuzzleType, &ds.ImageString)
		})
}

func (s *sqlServer) DailySolves(ctx context.Context) iter.Seq2[srcDailySolve, error] {
	return s.rows(ctx, `
		SELECT SolveID, UserID, SolveTime, SolveDate, SolveStatus
		FROM DailySolves ORDER BY SolveID`,
		func(r *sql.Rows) (ds srcDailySolve, err error) {
			return ds, r.Scan(&ds.SolveID, &ds.UserID, &ds.SolveTime, &ds.SolveDate, &ds.SolveStatus)
		})
}

func (s *sqlServer) DailyReminders(ctx context.Context) iter.Seq2[srcDailyReminder, error] {
	return s.rows(ctx, `
		SELECT ReminderID, UserID, ReminderTime, Timezone, IsActive, LastSentDate, CreatedAt, UpdatedAt
		FROM DailyReminders ORDER BY ReminderID`,
		func(r *sql.Rows) (dr srcDailyReminder, err error) {
			return dr, r.Scan(&dr.ReminderID, &dr.UserID, &dr.ReminderTime, &dr.Timezone, &dr.IsActive,
				&dr.LastSentDate, &dr.CreatedAt, &dr.UpdatedAt)
		})
}

func (s *sqlServer) CommandLogs(ctx context.Context) iter.Seq2[srcCommandLog, error] {
	return s.rows(ctx, `
		SELECT LogID, CommandName, UserTime
		FROM CommandLog ORDER BY LogID`,
		func(r *sql.Rows) (cl srcCommandLog, err error) {
			return cl, r.Scan(&cl.LogID, &cl.CommandName, &cl.UserTime)
		})
}

func (s *sqlServer) CommandTracks(ctx context.Context) iter.Seq2[srcCommandTrack, error] {
	return s.rows(ctx, `
		SELECT CommandName, UsageMonth, UsageCount
		FROM CommandTrack ORDER BY CommandName, UsageMonth`,
		func(r *sql.Rows) (ct srcCommandTrack, err error) {
			return ct, r.Scan(&ct.CommandName, &ct.UsageMonth, &ct.UsageCount)
		})
}

// keptRows maps each table Kept and RawSums accept to the rows the copy keeps
// from it, for a FROM clause: the table itself, or for the two daily tables
// the first row per key by id, worked out in SQL apart from the copy's own
// trackers. The name goes into the query, so it must be one of these.
var keptRows = map[string]string{
	"Users": "Users", "SolveTimes": "SolveTimes", "UserStats": "UserStats",
	"DailyScramble":  firstPer("DailyScramble", "ScrambleDate", "ScrambleID"),
	"DailySolves":    firstPer("DailySolves", "UserID, SolveDate", "SolveID"),
	"DailyReminders": "DailyReminders", "CommandLog": "CommandLog", "CommandTrack": "CommandTrack",
}

// firstPer is a derived table of table's rows with the lowest id for each
// value of key.
func firstPer(table, key, id string) string {
	return fmt.Sprintf(`(
		SELECT * FROM (
			SELECT *, ROW_NUMBER() OVER (PARTITION BY %s ORDER BY %s) AS nth FROM %s
		) AS numbered WHERE nth = 1
	) AS kept`, key, id, table)
}

func (s *sqlServer) Kept(ctx context.Context, table string) (int64, error) {
	from, ok := keptRows[table]
	if !ok {
		return 0, fmt.Errorf("azure sql: count: unknown table %q", table)
	}
	var n int64
	if err := s.db.QueryRowContext(ctx, "SELECT COUNT_BIG(*) FROM "+from).Scan(&n); err != nil {
		return 0, fmt.Errorf("azure sql: count %s: %w", table, err)
	}
	return n, nil
}

func (s *sqlServer) RawSums(ctx context.Context, table string) (map[int64]int64, error) {
	if table != "SolveTimes" && table != "DailySolves" {
		return nil, fmt.Errorf("azure sql: raw sums: unknown table %q", table)
	}
	query := `
		SELECT UserID,
		       SUM(CAST(ROUND(SolveTime * 100, 0) AS bigint))
		       - 200 * SUM(CASE WHEN SolveStatus = '+2' THEN 1 ELSE 0 END)
		FROM ` + keptRows[table] + `
		WHERE UserID IS NOT NULL
		GROUP BY UserID`
	rows, err := s.db.QueryContext(ctx, query)
	if err != nil {
		return nil, fmt.Errorf("azure sql: raw sums %s: %w", table, err)
	}
	defer rows.Close()
	sums := map[int64]int64{}
	for rows.Next() {
		var userID, sum int64
		if err := rows.Scan(&userID, &sum); err != nil {
			return nil, fmt.Errorf("azure sql: raw sums %s: %w", table, err)
		}
		sums[userID] = sum
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("azure sql: raw sums %s: %w", table, err)
	}
	return sums, nil
}

func (s *sqlServer) TimeZone(ctx context.Context) (string, error) {
	var tz string
	if err := s.db.QueryRowContext(ctx, "SELECT CURRENT_TIMEZONE()").Scan(&tz); err != nil {
		return "", fmt.Errorf("azure sql: time zone: %w", err)
	}
	return tz, nil
}

func (s *sqlServer) DuelMatches(ctx context.Context) (n int64, exists bool, err error) {
	if err := s.db.QueryRowContext(ctx, "SELECT CASE WHEN OBJECT_ID('dbo.DuelMatches') IS NULL THEN 0 ELSE 1 END").Scan(&exists); err != nil {
		return 0, false, fmt.Errorf("azure sql: duel matches: %w", err)
	}
	if !exists {
		return 0, false, nil
	}
	if err := s.db.QueryRowContext(ctx, "SELECT COUNT_BIG(*) FROM dbo.DuelMatches").Scan(&n); err != nil {
		return 0, true, fmt.Errorf("azure sql: duel matches: %w", err)
	}
	return n, true, nil
}
