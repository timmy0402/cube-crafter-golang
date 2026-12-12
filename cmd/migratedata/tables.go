package main

import (
	"context"
	"errors"
	"fmt"
	"iter"
	"time"
)

// table is one table to copy: where it comes from, where it goes, and its rows
// transformed for PostgreSQL.
type table struct {
	source   string   // Azure SQL table
	target   string   // PostgreSQL table
	columns  []string // target columns, in the order rows gives values
	idColumn string   // identity column, moved past its maximum after the copy; "" if none
	// rows streams the source rows as target values. A row that can't be
	// copied yields a *problem, and a row the copy skips yields a *duplicate;
	// any other error means the read failed.
	rows func(ctx context.Context, src source) iter.Seq2[[]any, error]
}

// tables returns every table in key order: users first, then the tables that
// reference it. Each call has its own duplicate trackers, so check and copy
// each start fresh. The source reads every table in id order, so the first row
// a tracker sees for a key is the one with the lowest id.
func tables() []table {
	scrambleDates := map[time.Time]int64{} // date -> first ScrambleID
	type entry struct {
		userID int64
		date   time.Time
	}
	dailyEntries := map[entry]int64{} // (user, date) -> first SolveID

	return []table{
		{
			source: "Users", target: "users", idColumn: "user_id",
			columns: []string{"user_id", "discord_id", "username", "join_date"},
			rows: func(ctx context.Context, src source) iter.Seq2[[]any, error] {
				return transformed(src.Users(ctx), userRow)
			},
		},
		{
			source: "SolveTimes", target: "solve_times", idColumn: "time_id",
			columns: []string{"time_id", "user_id", "puzzle_type", "raw_cs", "penalty", "solve_at"},
			rows: func(ctx context.Context, src source) iter.Seq2[[]any, error] {
				return transformed(src.SolveTimes(ctx), solveTimeRow)
			},
		},
		{
			source: "UserStats", target: "user_stats", idColumn: "stat_id",
			columns: []string{"stat_id", "user_id", "puzzle_type", "best_single_cs", "best_ao5_cs", "best_ao12_cs"},
			rows: func(ctx context.Context, src source) iter.Seq2[[]any, error] {
				return transformed(src.UserStats(ctx), userStatRow)
			},
		},
		{
			source: "DailyScramble", target: "daily_scrambles", idColumn: "scramble_id",
			columns: []string{"scramble_id", "scramble_date", "puzzle_type", "scramble_text", "image"},
			rows: func(ctx context.Context, src source) iter.Seq2[[]any, error] {
				return transformed(src.DailyScrambles(ctx), func(r srcDailyScramble) ([]any, error) {
					date := asUTC(r.ScrambleDate)
					if first, dup := scrambleDates[date]; dup {
						return nil, &duplicate{problem{"DailyScramble", fmt.Sprintf("ScrambleID %d", r.ScrambleID),
							fmt.Errorf("second scramble for %s; ScrambleID %d is kept", date.Format(time.DateOnly), first)}}
					}
					scrambleDates[date] = r.ScrambleID
					return dailyScrambleRow(r)
				})
			},
		},
		{
			source: "DailySolves", target: "daily_solves", idColumn: "solve_id",
			columns: []string{"solve_id", "user_id", "raw_cs", "penalty", "solve_date"},
			rows: func(ctx context.Context, src source) iter.Seq2[[]any, error] {
				return transformed(src.DailySolves(ctx), func(r srcDailySolve) ([]any, error) {
					if r.UserID != nil {
						e := entry{*r.UserID, asUTC(r.SolveDate)}
						if first, dup := dailyEntries[e]; dup {
							return nil, &duplicate{problem{"DailySolves", fmt.Sprintf("SolveID %d", r.SolveID),
								fmt.Errorf("second entry by UserID %d on %s; SolveID %d is kept", e.userID, e.date.Format(time.DateOnly), first)}}
						}
						dailyEntries[e] = r.SolveID
					}
					return dailySolveRow(r)
				})
			},
		},
		{
			source: "DailyReminders", target: "daily_reminders", idColumn: "reminder_id",
			columns: []string{"reminder_id", "user_id", "reminder_time", "timezone", "is_active", "last_sent_date", "created_at", "updated_at"},
			rows: func(ctx context.Context, src source) iter.Seq2[[]any, error] {
				return transformed(src.DailyReminders(ctx), dailyReminderRow)
			},
		},
		{
			source: "CommandLog", target: "command_log", idColumn: "log_id",
			columns: []string{"log_id", "command_name", "used_at"},
			rows: func(ctx context.Context, src source) iter.Seq2[[]any, error] {
				return transformed(src.CommandLogs(ctx), commandLogRow)
			},
		},
		{
			source: "CommandTrack", target: "command_track",
			columns: []string{"command_name", "usage_month", "usage_count"},
			rows: func(ctx context.Context, src source) iter.Seq2[[]any, error] {
				return transformed(src.CommandTracks(ctx), commandTrackRow)
			},
		},
	}
}

// transformed applies conv to every row of seq. A read error ends the
// sequence; a row conv refuses or skips yields its *problem or *duplicate and
// the sequence goes on, so check can list them all.
func transformed[T any](seq iter.Seq2[T, error], conv func(T) ([]any, error)) iter.Seq2[[]any, error] {
	return func(yield func([]any, error) bool) {
		for r, err := range seq {
			if err != nil {
				yield(nil, err)
				return
			}
			if !yield(conv(r)) {
				return
			}
		}
	}
}

// isProblem reports whether err is a row that can't be copied, rather than a
// failed read.
func isProblem(err error) bool {
	_, ok := errors.AsType[*problem](err)
	return ok
}

// isDuplicate reports whether err is a row the copy skips.
func isDuplicate(err error) bool {
	_, ok := errors.AsType[*duplicate](err)
	return ok
}
