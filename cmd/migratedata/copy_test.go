package main

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"cubecrafter/app/adapter/postgres"
	"cubecrafter/app/domain/civil"
	"cubecrafter/app/domain/puzzle"
	"cubecrafter/app/domain/reminder"
	"cubecrafter/app/domain/solve"
)

var dec8 = civil.Date{Year: 2026, Month: time.December, Day: 8}

func TestCopyAll(t *testing.T) {
	pool := newTestPool(t)
	if err := copyAll(t.Context(), pool, sampleSource(), quietLogger); err != nil {
		t.Fatal(err)
	}
	c := postgres.NewClient(pool)
	ctx := t.Context()

	if u, ok, err := c.GetUser(ctx, 500); err != nil || !ok || u.ID != 5 || u.Name != "alice" {
		t.Errorf("user 500 = %+v, %v, %v; want user_id 5, alice", u, ok, err)
	}

	// The +2 comes back out of the stored 14.00, and ids are kept.
	a, userID, p, ok, err := c.GetSolveTime(ctx, 11)
	if err != nil || !ok || a.Raw != 12*time.Second || a.Penalty != solve.PenaltyPlus2 ||
		userID != 5 || p != puzzle.Cube3 || !a.At.Equal(day.Add(2*time.Hour)) {
		t.Errorf("solve 11 = %+v, user %d, %v; want 12.00 +2 by user 5 on 3x3 at 02:00 UTC", a, userID, p)
	}
	// A NULL status is Completed.
	if a, _, p, _, err := c.GetSolveTime(ctx, 12); err != nil || a.Raw != 9500*time.Millisecond ||
		a.Penalty != solve.PenaltyNone || p != puzzle.Cube2 {
		t.Errorf("solve 12 = %+v, %v, %v; want 9.50 Completed on 2x2", a, p, err)
	}

	if b, err := c.GetUserStat(ctx, 5, puzzle.Cube3); err != nil || b.Single == nil || *b.Single != 12340*time.Millisecond || b.Ao5 != nil {
		t.Errorf("user 5's 3x3 bests = %+v, %v; want single 12.34, no Ao5", b, err)
	}
	if d, ok, err := c.GetDailyScramble(ctx, dec8); err != nil || !ok || d.Scramble != "R U R' U'" {
		t.Errorf("daily scramble = %+v, %v, %v", d, ok, err)
	}
	// The daily's FLOAT 15.67 loses its +2 too.
	if e, ok, err := c.GetDailySolve(ctx, 5, dec8); err != nil || !ok || e.Attempt.Raw != 13670*time.Millisecond || e.Attempt.Penalty != solve.PenaltyPlus2 {
		t.Errorf("daily entry = %+v, %v, %v; want 13.67 +2", e, ok, err)
	}
	ny, err := reminder.ParseSchedule("09:00", "America/New_York")
	if err != nil {
		t.Fatal(err)
	}
	if r, ok, err := c.GetDailyReminder(ctx, 5); err != nil || !ok || !r.Schedule.Equal(ny) || r.LastSent != dec8 || !r.Active {
		t.Errorf("reminder = %+v, %v, %v; want 09:00 New York, active, last sent 2026-12-08", r, ok, err)
	}

	var month string
	var uses int
	if err := pool.QueryRow(ctx, "SELECT usage_month, usage_count FROM command_track WHERE command_name = 'scramble'").Scan(&month, &uses); err != nil || month != "2026-12" || uses != 4 {
		t.Errorf("command_track = %s %d, %v; want 2026-12 4", month, uses, err)
	}

	// New rows get ids after the copied ones.
	if u, err := c.EnsureUser(ctx, 1000, "carol"); err != nil || u.ID != 10 {
		t.Errorf("first new user = %+v, %v; want user_id 10", u, err)
	}
	if id, err := c.InsertSolveTime(ctx, 5, puzzle.Cube3, solve.Attempt{Raw: time.Second}); err != nil || id != 16 {
		t.Errorf("first new solve = time_id %d, %v; want 16", id, err)
	}
}

// TestCopyAllSkipsDuplicates checks that copy keeps the daily scramble and the
// daily entry with the lowest id, skips the later ones, and still passes
// verify.
func TestCopyAllSkipsDuplicates(t *testing.T) {
	pool := newTestPool(t)
	src := sampleSource()
	src.dailyScrambles = append(src.dailyScrambles,
		srcDailyScramble{ScrambleID: 30, ScrambleText: "F", ScrambleDate: day, PuzzleType: "3x3", ImageString: "iVBORw0KGgo="})
	src.dailySolves = append(src.dailySolves,
		srcDailySolve{SolveID: 40, UserID: new(int64(5)), SolveTime: 11, SolveDate: day, SolveStatus: "Completed"})
	if err := copyAll(t.Context(), pool, src, quietLogger); err != nil {
		t.Fatal(err)
	}
	c := postgres.NewClient(pool)
	ctx := t.Context()

	if d, ok, err := c.GetDailyScramble(ctx, dec8); err != nil || !ok || d.Scramble != "R U R' U'" {
		t.Errorf("daily scramble = %+v, %v, %v; want ScrambleID 2's R U R' U'", d, ok, err)
	}
	if e, ok, err := c.GetDailySolve(ctx, 5, dec8); err != nil || !ok || e.Attempt.Raw != 13670*time.Millisecond {
		t.Errorf("daily entry = %+v, %v, %v; want SolveID 4's 13.67", e, ok, err)
	}
	var scrambles, entries int
	err := pool.QueryRow(ctx, "SELECT (SELECT count(*) FROM daily_scrambles), (SELECT count(*) FROM daily_solves)").
		Scan(&scrambles, &entries)
	if err != nil || scrambles != 1 || entries != 1 {
		t.Errorf("copied %d scrambles and %d entries, %v; want 1 of each", scrambles, entries, err)
	}
}

// TestCopyAllRollsBack checks that a failed copy leaves PostgreSQL as it was:
// the earlier copy is still there, not truncated.
func TestCopyAllRollsBack(t *testing.T) {
	pool := newTestPool(t)
	if err := copyAll(t.Context(), pool, sampleSource(), quietLogger); err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name    string
		src     func() *fakeSource
		wantErr string
	}{
		{"a refused row", func() *fakeSource {
			src := sampleSource()
			src.solveTimes = append(src.solveTimes,
				srcSolveTime{TimeID: 20, UserID: nil, SolveTime: "10.00", PuzzleType: "3x3", SolveStatus: new("Completed")})
			return src
		}, "SolveTimes TimeID 20: UserID is NULL"},
		{"a row count that doesn't match", func() *fakeSource {
			src := sampleSource()
			src.keptBias = map[string]int64{"Users": 1}
			return src
		}, "users has 2 rows, Users has 3"},
		{"a raw_cs sum that doesn't match", func() *fakeSource {
			src := sampleSource()
			src.sumBias = 1
			return src
		}, "solve_times raw_cs sums differ for 2 users"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			src := tt.src()
			src.users[0].Username = "renamed" // would show if anything committed
			err := copyAll(t.Context(), pool, src, quietLogger)
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("copyAll = %v, want an error containing %q", err, tt.wantErr)
			}
			u, ok, err := postgres.NewClient(pool).GetUser(t.Context(), 500)
			if err != nil || !ok || u.Name != "alice" {
				t.Fatalf("user 500 after a failed copy = %+v, %v, %v; want the earlier copy's alice", u, ok, err)
			}
		})
	}
}

func TestCopyAllWrongVersion(t *testing.T) {
	pool := newTestPool(t)
	latest, err := latestMigration()
	if err != nil {
		t.Fatal(err)
	}
	// Pretend the database is one migration behind, inside a transaction that
	// is rolled back, so other tests see the real version.
	tx, err := pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(t.Context())
	if _, err := tx.Exec(t.Context(), "UPDATE schema_migrations SET version = version - 1"); err != nil {
		t.Fatal(err)
	}
	// A pgx.Tx can Begin too, so copyAll runs in a savepoint of tx.
	err = copyAll(t.Context(), tx, sampleSource(), quietLogger)
	if err == nil || !strings.Contains(err.Error(), fmt.Sprintf("want %d", latest)) {
		t.Fatalf("copyAll on migration %d = %v, want a version error", latest-1, err)
	}
}
