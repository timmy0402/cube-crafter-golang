package main

import (
	"context"
	"fmt"
	"io"
	"iter"
	"log/slog"
	"math"
	"os"
	"strconv"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"cubecrafter/app/adapter/postgres"
)

// testPool is connected to TEST_DATABASE_URL, or nil when it is unset, in
// which case the database tests skip. Point it at a throwaway database.
var testPool *pgxpool.Pool

// testDBLock is the advisory lock key every package with database tests holds
// for its whole run; app/adapter/postgres uses the same value. go test runs
// packages in parallel, and without it one package would truncate or drop the
// tables another is using.
const testDBLock = 0x63756265

func TestMain(m *testing.M) {
	os.Exit(runTests(m))
}

func runTests(m *testing.M) int {
	connString := os.Getenv("TEST_DATABASE_URL")
	if connString == "" {
		return m.Run()
	}
	ctx := context.Background()
	lock, err := pgx.Connect(ctx, connString)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	defer lock.Close(ctx) // closing the session releases the lock
	if _, err := lock.Exec(ctx, "SELECT pg_advisory_lock($1)", testDBLock); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	if err := postgres.Migrate(connString, "up"); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	pool, err := postgres.NewPool(ctx, connString)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	defer pool.Close()
	testPool = pool
	return m.Run()
}

// newTestPool returns the pool on an empty database, or skips the test when
// TEST_DATABASE_URL is unset.
func newTestPool(t *testing.T) *pgxpool.Pool {
	t.Helper()
	if testPool == nil {
		t.Skip("TEST_DATABASE_URL is not set")
	}
	_, err := testPool.Exec(t.Context(), `
		TRUNCATE users, solve_times, user_stats, daily_scrambles, daily_solves,
		         daily_reminders, command_log, command_track
		RESTART IDENTITY CASCADE`)
	if err != nil {
		t.Fatalf("truncate: %v", err)
	}
	return testPool
}

// quietLogger discards copy's progress lines.
var quietLogger = slog.New(slog.NewTextHandler(io.Discard, nil))

// fakeSource is an in-memory Azure SQL.
type fakeSource struct {
	users          []srcUser
	solveTimes     []srcSolveTime
	userStats      []srcUserStat
	dailyScrambles []srcDailyScramble
	dailySolves    []srcDailySolve
	dailyReminders []srcDailyReminder
	commandLogs    []srcCommandLog
	commandTracks  []srcCommandTrack

	keptBias map[string]int64 // added to Kept, to make verify fail
	sumBias  int64            // added to every SolveTimes raw sum, likewise
}

func seq[T any](rows []T) iter.Seq2[T, error] {
	return func(yield func(T, error) bool) {
		for _, r := range rows {
			if !yield(r, nil) {
				return
			}
		}
	}
}

func (f *fakeSource) Users(context.Context) iter.Seq2[srcUser, error] { return seq(f.users) }
func (f *fakeSource) SolveTimes(context.Context) iter.Seq2[srcSolveTime, error] {
	return seq(f.solveTimes)
}
func (f *fakeSource) UserStats(context.Context) iter.Seq2[srcUserStat, error] {
	return seq(f.userStats)
}
func (f *fakeSource) DailyScrambles(context.Context) iter.Seq2[srcDailyScramble, error] {
	return seq(f.dailyScrambles)
}
func (f *fakeSource) DailySolves(context.Context) iter.Seq2[srcDailySolve, error] {
	return seq(f.dailySolves)
}
func (f *fakeSource) DailyReminders(context.Context) iter.Seq2[srcDailyReminder, error] {
	return seq(f.dailyReminders)
}
func (f *fakeSource) CommandLogs(context.Context) iter.Seq2[srcCommandLog, error] {
	return seq(f.commandLogs)
}
func (f *fakeSource) CommandTracks(context.Context) iter.Seq2[srcCommandTrack, error] {
	return seq(f.commandTracks)
}

func (f *fakeSource) Kept(_ context.Context, table string) (int64, error) {
	n := map[string]int{
		"Users": len(f.users), "SolveTimes": len(f.solveTimes), "UserStats": len(f.userStats),
		"DailyScramble": len(f.keptDailyScrambles()), "DailySolves": len(f.keptDailySolves()),
		"DailyReminders": len(f.dailyReminders), "CommandLog": len(f.commandLogs), "CommandTrack": len(f.commandTracks),
	}
	got, ok := n[table]
	if !ok {
		return 0, fmt.Errorf("unknown table %q", table)
	}
	return int64(got) + f.keptBias[table], nil
}

// keptDailyScrambles and keptDailySolves keep the lowest id per date, or per
// user and date, the way the source's ROW_NUMBER() does: on their own, not
// through the copy's trackers.
func (f *fakeSource) keptDailyScrambles() []srcDailyScramble {
	return lowestPer(f.dailyScrambles,
		func(r srcDailyScramble) time.Time { return r.ScrambleDate },
		func(r srcDailyScramble) int64 { return r.ScrambleID })
}

func (f *fakeSource) keptDailySolves() []srcDailySolve {
	type key struct {
		userID int64
		null   bool // PARTITION BY puts every NULL UserID in one partition
		date   time.Time
	}
	return lowestPer(f.dailySolves,
		func(r srcDailySolve) key {
			if r.UserID == nil {
				return key{null: true, date: r.SolveDate}
			}
			return key{userID: *r.UserID, date: r.SolveDate}
		},
		func(r srcDailySolve) int64 { return r.SolveID })
}

// lowestPer keeps, for each key, the row with the lowest id, whatever order
// rows are in.
func lowestPer[T any, K comparable](rows []T, key func(T) K, id func(T) int64) []T {
	lowest := map[K]int64{}
	for _, r := range rows {
		if l, ok := lowest[key(r)]; !ok || id(r) < l {
			lowest[key(r)] = id(r)
		}
	}
	var kept []T
	for _, r := range rows {
		if lowest[key(r)] == id(r) {
			kept = append(kept, r)
		}
	}
	return kept
}

// RawSums works the sums out its own way, from floats as T-SQL would, rather
// than through the transform under test.
func (f *fakeSource) RawSums(_ context.Context, table string) (map[int64]int64, error) {
	sums := map[int64]int64{}
	add := func(userID *int64, secs float64, status string) {
		if userID == nil {
			return
		}
		cs := int64(math.Round(secs * 100))
		if status == "+2" {
			cs -= 200
		}
		sums[*userID] += cs
	}
	switch table {
	case "SolveTimes":
		for _, r := range f.solveTimes {
			secs, err := strconv.ParseFloat(r.SolveTime, 64)
			if err != nil {
				return nil, err
			}
			status := ""
			if r.SolveStatus != nil {
				status = *r.SolveStatus
			}
			add(r.UserID, secs, status)
		}
		for id := range sums {
			sums[id] += f.sumBias
		}
	case "DailySolves":
		for _, r := range f.keptDailySolves() {
			add(r.UserID, r.SolveTime, r.SolveStatus)
		}
	default:
		return nil, fmt.Errorf("unknown table %q", table)
	}
	return sums, nil
}

func (f *fakeSource) TimeZone(context.Context) (string, error) {
	return "(UTC) Coordinated Universal Time", nil
}

func (f *fakeSource) DuelMatches(context.Context) (int64, bool, error) { return 3, true, nil }

var day = time.Date(2026, time.December, 8, 0, 0, 0, 0, time.UTC)

// sampleSource has one or two rows in every table, every one copyable: a +2
// folded into both kinds of stored time, a NULL status, and an MM-yyyy month.
func sampleSource() *fakeSource {
	return &fakeSource{
		users: []srcUser{
			{UserID: 5, DiscordID: 500, Username: "alice", JoinDate: day},
			{UserID: 9, DiscordID: 900, Username: "bob", JoinDate: day},
		},
		solveTimes: []srcSolveTime{
			{TimeID: 10, UserID: new(int64(5)), SolveTime: "12.34", PuzzleType: "3x3", SolveAt: day.Add(1 * time.Hour), SolveStatus: new("Completed")},
			{TimeID: 11, UserID: new(int64(5)), SolveTime: "14.00", PuzzleType: "3x3", SolveAt: day.Add(2 * time.Hour), SolveStatus: new("+2")},
			{TimeID: 12, UserID: new(int64(5)), SolveTime: "9.5", PuzzleType: "2x2", SolveAt: day.Add(3 * time.Hour), SolveStatus: nil},
			{TimeID: 15, UserID: new(int64(9)), SolveTime: "20.00", PuzzleType: "PYRA", SolveAt: day.Add(4 * time.Hour), SolveStatus: new("DNF")},
		},
		userStats: []srcUserStat{
			{StatID: 3, UserID: 5, PuzzleType: "3x3", BestSingle: new("12.34")},
		},
		dailyScrambles: []srcDailyScramble{
			{ScrambleID: 2, ScrambleText: "R U R' U'", ScrambleDate: day, PuzzleType: "3x3", ImageString: "iVBORw0KGgo="},
		},
		dailySolves: []srcDailySolve{
			{SolveID: 4, UserID: new(int64(5)), SolveTime: 15.67, SolveDate: day, SolveStatus: "+2"},
		},
		dailyReminders: []srcDailyReminder{
			{ReminderID: 6, UserID: 5, ReminderTime: "09:00", Timezone: "America/New_York", IsActive: true,
				LastSentDate: new(day), CreatedAt: day, UpdatedAt: day},
		},
		commandLogs: []srcCommandLog{
			{LogID: 7, CommandName: new("scramble"), UseTime: new(day)},
		},
		commandTracks: []srcCommandTrack{
			{CommandName: "scramble", UsageMonth: "12-2026", UsageCount: 4},
		},
	}
}
