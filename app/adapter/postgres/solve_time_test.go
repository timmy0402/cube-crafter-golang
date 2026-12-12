package postgres

import (
	"testing"
	"time"

	"cubecrafter/app/domain/puzzle"
	"cubecrafter/app/domain/solve"
)

func TestInsertAndGetSolveTime(t *testing.T) {
	c := newTestClient(t)
	userID := newUser(t, c, 42)
	at := time.Date(2026, time.December, 8, 10, 0, 0, 0, time.UTC)

	in := attempt(1234, solve.PenaltyPlus2, at)
	timeID, err := c.InsertSolveTime(t.Context(), userID, puzzle.Cube3, in)
	if err != nil {
		t.Fatal(err)
	}
	got, gotUser, p, ok, err := c.GetSolveTime(t.Context(), timeID)
	if err != nil || !ok {
		t.Fatalf("GetSolveTime = ok %v, err %v; want the solve", ok, err)
	}
	in.ID = timeID
	if !sameAttempt(got, in) || gotUser != userID || p != puzzle.Cube3 {
		t.Fatalf("GetSolveTime = %+v, user %d, %v; want %+v, user %d, 3x3", got, gotUser, p, in, userID)
	}

	// The +2 stays in the penalty column.
	var rawCS int
	if err := c.db.QueryRow(t.Context(), "SELECT raw_cs FROM solve_times WHERE time_id = $1", timeID).Scan(&rawCS); err != nil {
		t.Fatal(err)
	}
	if rawCS != 1234 {
		t.Fatalf("raw_cs = %d, want 1234: a +2 must not be folded in", rawCS)
	}

	if _, _, _, ok, err := c.GetSolveTime(t.Context(), timeID+1); err != nil || ok {
		t.Fatalf("GetSolveTime(missing) = ok %v, err %v; want ok false, err nil", ok, err)
	}
}

func TestInsertSolveTimeAtNow(t *testing.T) {
	c := newTestClient(t)
	userID := newUser(t, c, 42)

	before := time.Now()
	timeID, err := c.InsertSolveTime(t.Context(), userID, puzzle.Cube2, attempt(500, solve.PenaltyNone, time.Time{}))
	if err != nil {
		t.Fatal(err)
	}
	got, _, _, _, err := c.GetSolveTime(t.Context(), timeID)
	if err != nil {
		t.Fatal(err)
	}
	// The database's clock may differ a little from this machine's.
	if d := got.At.Sub(before); d < -time.Minute || d > time.Minute {
		t.Fatalf("solve_at = %v, want about now (%v)", got.At, before)
	}
}

func TestInsertSolveTimeInvalidPuzzle(t *testing.T) {
	c := newTestClient(t)
	userID := newUser(t, c, 42)
	if _, err := c.InsertSolveTime(t.Context(), userID, puzzle.Puzzle(0), attempt(500, solve.PenaltyNone, time.Time{})); err == nil {
		t.Fatal("InsertSolveTime with the zero Puzzle succeeded, want an error")
	}
}

// TestSolveTimesNewestFirst pins down the one order every list of attempts
// uses: solve_at DESC, then time_id DESC for solves at the same instant.
func TestSolveTimesNewestFirst(t *testing.T) {
	c := newTestClient(t)
	alice := newUser(t, c, 1)
	bob := newUser(t, c, 2)
	day := time.Date(2026, time.December, 8, 0, 0, 0, 0, time.UTC)

	insert := func(userID int64, p puzzle.Puzzle, cs int, at time.Time) int64 {
		t.Helper()
		id, err := c.InsertSolveTime(t.Context(), userID, p, attempt(cs, solve.PenaltyNone, at))
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	// Inserted out of order. The last two share an instant.
	mid := insert(alice, puzzle.Cube3, 1100, day.Add(2*time.Hour))
	oldest := insert(alice, puzzle.Cube3, 1000, day.Add(1*time.Hour))
	tieFirst := insert(alice, puzzle.Cube3, 1200, day.Add(3*time.Hour))
	tieSecond := insert(alice, puzzle.Cube3, 1300, day.Add(3*time.Hour))
	insert(alice, puzzle.Cube2, 400, day.Add(4*time.Hour)) // another puzzle
	insert(bob, puzzle.Cube3, 900, day.Add(5*time.Hour))   // another user

	all, err := c.AllSolveTimes(t.Context(), alice, puzzle.Cube3)
	if err != nil {
		t.Fatal(err)
	}
	want := []int64{tieSecond, tieFirst, mid, oldest}
	if len(all) != len(want) {
		t.Fatalf("AllSolveTimes returned %d solves, want %d", len(all), len(want))
	}
	for i, a := range all {
		if a.ID != want[i] {
			t.Fatalf("AllSolveTimes[%d] = time_id %d, want %d (order %v)", i, a.ID, want[i], want)
		}
	}

	recent, err := c.RecentSolveTimes(t.Context(), alice, puzzle.Cube3, 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(recent) != 2 || recent[0].ID != tieSecond || recent[1].ID != tieFirst {
		t.Fatalf("RecentSolveTimes(2) = %+v, want time_ids %d, %d", recent, tieSecond, tieFirst)
	}

	none, err := c.AllSolveTimes(t.Context(), bob, puzzle.Cube7)
	if err != nil || len(none) != 0 {
		t.Fatalf("AllSolveTimes with no history = %v, %v; want none", none, err)
	}
}

func TestUpdateSolveTime(t *testing.T) {
	c := newTestClient(t)
	userID := newUser(t, c, 42)
	at := time.Date(2026, time.December, 8, 10, 0, 0, 0, time.UTC)
	timeID, err := c.InsertSolveTime(t.Context(), userID, puzzle.Cube3, attempt(1234, solve.PenaltyNone, at))
	if err != nil {
		t.Fatal(err)
	}

	if err := c.UpdateSolveTime(t.Context(), timeID, attempt(1234, solve.PenaltyDNF, time.Time{})); err != nil {
		t.Fatal(err)
	}
	got, gotUser, p, _, err := c.GetSolveTime(t.Context(), timeID)
	if err != nil {
		t.Fatal(err)
	}
	want := solve.Attempt{ID: timeID, Raw: centis(1234), Penalty: solve.PenaltyDNF, At: at}
	if !sameAttempt(got, want) || gotUser != userID || p != puzzle.Cube3 {
		t.Fatalf("after update = %+v, want %+v with user and puzzle unchanged", got, want)
	}

	if err := c.UpdateSolveTime(t.Context(), timeID+1, want); err == nil {
		t.Fatal("UpdateSolveTime(missing) succeeded, want an error")
	}
}

func TestDeleteSolveTime(t *testing.T) {
	c := newTestClient(t)
	userID := newUser(t, c, 42)
	timeID, err := c.InsertSolveTime(t.Context(), userID, puzzle.Cube3, attempt(1234, solve.PenaltyNone, time.Time{}))
	if err != nil {
		t.Fatal(err)
	}

	if err := c.DeleteSolveTime(t.Context(), timeID); err != nil {
		t.Fatal(err)
	}
	if _, _, _, ok, err := c.GetSolveTime(t.Context(), timeID); err != nil || ok {
		t.Fatalf("GetSolveTime after delete = ok %v, err %v; want ok false", ok, err)
	}
	if err := c.DeleteSolveTime(t.Context(), timeID); err == nil {
		t.Fatal("deleting a deleted solve succeeded, want an error")
	}
}
