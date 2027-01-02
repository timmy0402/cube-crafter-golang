package postgres

import (
	"context"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"cubecrafter/app/domain/solve"
)

// testPool is connected to TEST_DATABASE_URL, or nil when it is unset, in
// which case every database test skips. Point it at a throwaway database: the
// tests revert all migrations and truncate every table.
var testPool *pgxpool.Pool

// testDBLock is the advisory lock key every package with database tests holds
// for its whole run (cmd/migratedata uses the same value). go test runs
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

	// Up, down, up: checks that every down migration reverts its up cleanly.
	for _, direction := range []string{"up", "down", "up"} {
		if err := Migrate(connString, direction); err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
	}
	pool, err := NewPool(ctx, connString)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	defer pool.Close()
	testPool = pool
	return m.Run()
}

// newTestClient returns a Client on an empty database, or skips the test
// when TEST_DATABASE_URL is unset. Tests that use it must not run in parallel.
func newTestClient(t *testing.T) *Client {
	t.Helper()
	if testPool == nil {
		t.Skip("TEST_DATABASE_URL is not set")
	}
	_, err := testPool.Exec(t.Context(), `
		TRUNCATE users, solve_times, user_stats, daily_scrambles, daily_solves,
		         daily_reminders, command_log, command_track, level_roles,
		         level_role_members
		RESTART IDENTITY CASCADE`)
	if err != nil {
		t.Fatalf("truncate: %v", err)
	}
	return NewClient(testPool)
}

// count returns the number of rows in table.
func count(t *testing.T, c *Client, table string) int {
	t.Helper()
	var n int
	if err := c.db.QueryRow(t.Context(), "SELECT count(*) FROM "+table).Scan(&n); err != nil {
		t.Fatalf("count %s: %v", table, err)
	}
	return n
}

// newUser creates a user with this Discord ID and returns its user_id.
func newUser(t *testing.T, c *Client, discordID int64) int64 {
	t.Helper()
	u, err := c.EnsureUser(t.Context(), discordID, fmt.Sprintf("user%d", discordID))
	if err != nil {
		t.Fatal(err)
	}
	return u.ID
}

// centis returns n centiseconds, the unit of every time column.
func centis(n int) time.Duration { return time.Duration(n) * solve.Centisecond }

// attempt returns an attempt of n centiseconds with penalty p, solved at at.
func attempt(n int, p solve.Penalty, at time.Time) solve.Attempt {
	return solve.Attempt{Raw: centis(n), Penalty: p, At: at}
}

// sameAttempt compares two attempts, with At compared as an instant: a scanned
// timestamptz comes back in the local zone.
func sameAttempt(a, b solve.Attempt) bool {
	return a.ID == b.ID && a.Raw == b.Raw && a.Penalty == b.Penalty && a.At.Equal(b.At)
}
