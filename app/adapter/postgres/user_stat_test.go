package postgres

import (
	"testing"
	"time"

	"cubecrafter/app/domain/puzzle"
	"cubecrafter/app/domain/solve"
)

func TestUserStat(t *testing.T) {
	c := newTestClient(t)
	userID := newUser(t, c, 42)

	got, err := c.GetUserStat(t.Context(), userID, puzzle.Cube3)
	if err != nil {
		t.Fatal(err)
	}
	if got.Single != nil || got.Ao5 != nil || got.Ao12 != nil {
		t.Fatalf("GetUserStat with no row = %v, want every best nil", show(got))
	}

	first := solve.PersonalBests{Single: new(centis(950)), Ao5: new(centis(1100))}
	if err := c.UpsertUserStat(t.Context(), userID, puzzle.Cube3, first); err != nil {
		t.Fatal(err)
	}
	if got, err = c.GetUserStat(t.Context(), userID, puzzle.Cube3); err != nil {
		t.Fatal(err)
	}
	if show(got) != show(first) {
		t.Fatalf("GetUserStat = %v, want %v", show(got), show(first))
	}

	// A later recompute overwrites all three, and a nil best clears its
	// column: a deleted solve can take a best away.
	second := solve.PersonalBests{Single: new(centis(1000)), Ao12: new(centis(1200))}
	if err := c.UpsertUserStat(t.Context(), userID, puzzle.Cube3, second); err != nil {
		t.Fatal(err)
	}
	if got, err = c.GetUserStat(t.Context(), userID, puzzle.Cube3); err != nil {
		t.Fatal(err)
	}
	if show(got) != show(second) {
		t.Fatalf("after second upsert = %v, want %v", show(got), show(second))
	}
	if n := count(t, c, "user_stats"); n != 1 {
		t.Fatalf("user_stats has %d rows, want 1", n)
	}

	// Another puzzle has its own row.
	if got, err = c.GetUserStat(t.Context(), userID, puzzle.Cube2); err != nil || got.Single != nil {
		t.Fatalf("GetUserStat(2x2) = %v, %v; want no bests", show(got), err)
	}
}

// show formats bests for comparison and failure messages.
func show(b solve.PersonalBests) string {
	f := func(d *time.Duration) string {
		if d == nil {
			return "-"
		}
		return d.String()
	}
	return f(b.Single) + " / " + f(b.Ao5) + " / " + f(b.Ao12)
}
