package postgres

import (
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
)

func TestLogCommand(t *testing.T) {
	c := newTestClient(t)

	for _, name := range []string{"scramble", "scramble", "leaderboard"} {
		if err := c.LogCommand(t.Context(), name); err != nil {
			t.Fatal(err)
		}
	}
	if n := count(t, c, "command_log"); n != 3 {
		t.Fatalf("command_log has %d rows, want 3", n)
	}

	rows, err := c.db.Query(t.Context(),
		`SELECT command_name, usage_month, usage_count FROM command_track ORDER BY command_name`)
	if err != nil {
		t.Fatal(err)
	}
	got, err := pgx.CollectRows(rows, pgx.RowToStructByName[CommandTrack])
	if err != nil {
		t.Fatal(err)
	}
	// The month is read after logging, so a run that crosses midnight UTC at
	// a month's end could fail. That's rare enough to accept.
	month := time.Now().UTC().Format("2006-01")
	want := []CommandTrack{
		{CommandName: "leaderboard", UsageMonth: month, UsageCount: 1},
		{CommandName: "scramble", UsageMonth: month, UsageCount: 2},
	}
	if len(got) != len(want) || got[0] != want[0] || got[1] != want[1] {
		t.Fatalf("command_track = %+v, want %+v", got, want)
	}
}
