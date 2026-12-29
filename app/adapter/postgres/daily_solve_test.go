package postgres

import (
	"errors"
	"testing"
	"time"

	"cubecrafter/app/domain/challenge"
	"cubecrafter/app/domain/civil"
	"cubecrafter/app/domain/puzzle"
	"cubecrafter/app/domain/solve"
)

var (
	dec7 = civil.Date{Year: 2026, Month: time.December, Day: 7}
	dec8 = civil.Date{Year: 2026, Month: time.December, Day: 8}
)

func TestDailySolve(t *testing.T) {
	c := newTestClient(t)
	userID := newUser(t, c, 42)

	if _, ok, err := c.GetDailySolve(t.Context(), userID, dec8); err != nil || ok {
		t.Fatalf("GetDailySolve before insert = ok %v, err %v; want ok false", ok, err)
	}

	a := attempt(1234, solve.PenaltyPlus2, time.Time{})
	if err := c.InsertDailySolve(t.Context(), userID, dec8, a); err != nil {
		t.Fatal(err)
	}
	got, ok, err := c.GetDailySolve(t.Context(), userID, dec8)
	want := challenge.Entry{UserID: userID, Date: dec8, Attempt: a}
	if err != nil || !ok || got != want {
		t.Fatalf("GetDailySolve = %+v, %v, %v; want %+v", got, ok, err, want)
	}

	// The previous day is a different challenge.
	if err := c.InsertDailySolve(t.Context(), userID, dec7, a); err != nil {
		t.Fatalf("entry for another day: %v", err)
	}
}

// TestInsertDailySolveTwice checks the one-entry-per-day rule, and that
// refusing a second entry leaves the transaction usable.
func TestInsertDailySolveTwice(t *testing.T) {
	c := newTestClient(t)
	userID := newUser(t, c, 42)
	first := attempt(1000, solve.PenaltyNone, time.Time{})

	err := c.WithTx(t.Context(), func(tx *Client) error {
		if err := tx.InsertDailySolve(t.Context(), userID, dec8, first); err != nil {
			return err
		}
		err := tx.InsertDailySolve(t.Context(), userID, dec8, attempt(900, solve.PenaltyNone, time.Time{}))
		if !errors.Is(err, challenge.ErrAlreadyEntered) {
			t.Errorf("second InsertDailySolve = %v, want ErrAlreadyEntered", err)
		}
		// A unique violation would have aborted the transaction here.
		_, _, err = tx.GetDailySolve(t.Context(), userID, dec8)
		return err
	})
	if err != nil {
		t.Fatalf("transaction after a refused entry: %v", err)
	}
	got, _, err := c.GetDailySolve(t.Context(), userID, dec8)
	if err != nil || got.Attempt != first {
		t.Fatalf("entry = %+v, %v; want the first attempt %+v", got.Attempt, err, first)
	}
}

// TestLeaderboardManyMembers passes 3,000 member IDs, more than the 2,100
// parameters SQL Server allowed in one statement.
func TestLeaderboardManyMembers(t *testing.T) {
	c := newTestClient(t)
	const members = 3000
	_, err := c.db.Exec(t.Context(), `
		INSERT INTO users (discord_id, username)
		SELECT g, 'user' || g FROM generate_series(1, $1::int) g`, members+1)
	if err != nil {
		t.Fatal(err)
	}
	userID := func(discordID int64) int64 {
		t.Helper()
		u, ok, err := c.GetUser(t.Context(), discordID)
		if err != nil || !ok {
			t.Fatalf("GetUser(%d) = %v, %v", discordID, ok, err)
		}
		return u.ID
	}
	enter := func(discordID int64, d civil.Date, a solve.Attempt) {
		t.Helper()
		if err := c.InsertDailySolve(t.Context(), userID(discordID), d, a); err != nil {
			t.Fatal(err)
		}
	}
	enter(1, dec8, attempt(1500, solve.PenaltyNone, time.Time{}))
	enter(1500, dec8, attempt(1400, solve.PenaltyPlus2, time.Time{})) // 16.00 with the +2
	enter(3000, dec8, attempt(1300, solve.PenaltyDNF, time.Time{}))
	enter(2999, dec7, attempt(800, solve.PenaltyNone, time.Time{}))      // another day
	enter(members+1, dec8, attempt(700, solve.PenaltyNone, time.Time{})) // not a member

	// A level comes from the best 3x3 Ao12 only, and an entry whose user has no
	// 3x3 bests still counts.
	setAo12 := func(discordID int64, p puzzle.Puzzle, ao12 time.Duration) {
		t.Helper()
		if err := c.UpsertUserStat(t.Context(), userID(discordID), p, solve.PersonalBests{Ao12: &ao12}); err != nil {
			t.Fatal(err)
		}
	}
	setAo12(1, puzzle.Cube3, centis(1650))
	setAo12(1, puzzle.Cube2, centis(550))
	setAo12(1500, puzzle.Cube4, centis(4000))

	ids := make([]int64, members)
	for i := range members {
		ids[i] = int64(i + 1)
	}
	standings, err := c.Leaderboard(t.Context(), dec8, ids)
	if err != nil {
		t.Fatal(err)
	}
	challenge.Rank(standings)
	want := []challenge.Standing{
		{Username: "user1", Attempt: attempt(1500, solve.PenaltyNone, time.Time{}), Level: 20},
		{Username: "user1500", Attempt: attempt(1400, solve.PenaltyPlus2, time.Time{})},
		{Username: "user3000", Attempt: attempt(1300, solve.PenaltyDNF, time.Time{})},
	}
	if len(standings) != len(want) {
		t.Fatalf("Leaderboard = %+v, want %+v", standings, want)
	}
	for i := range want {
		if standings[i] != want[i] {
			t.Fatalf("Leaderboard[%d] = %+v, want %+v", i, standings[i], want[i])
		}
	}

	if none, err := c.Leaderboard(t.Context(), dec8, nil); err != nil || len(none) != 0 {
		t.Fatalf("Leaderboard with no members = %v, %v; want none", none, err)
	}
}
