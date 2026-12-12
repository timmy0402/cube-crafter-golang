package main

import (
	"strings"
	"testing"
	"time"

	"cubecrafter/app/adapter/postgres"
	"cubecrafter/app/domain/puzzle"
	"cubecrafter/app/domain/solve"
)

func TestParity(t *testing.T) {
	pool := newTestPool(t)
	c := postgres.NewClient(pool)
	ctx := t.Context()
	cs := func(n int) *time.Duration { return new(time.Duration(n) * solve.Centisecond) }

	alice, err := c.EnsureUser(ctx, 1, "alice")
	if err != nil {
		t.Fatal(err)
	}
	bob, err := c.EnsureUser(ctx, 2, "bob")
	if err != nil {
		t.Fatal(err)
	}
	// Alice: five 3x3 solves, newest last. Single 9.00, Ao5 11.00, no Ao12.
	for i, n := range []int{1000, 900, 1100, 1200, 1300} {
		a := solve.Attempt{Raw: time.Duration(n) * solve.Centisecond, At: day.Add(time.Duration(i) * time.Hour)}
		if _, err := c.InsertSolveTime(ctx, alice.ID, puzzle.Cube3, a); err != nil {
			t.Fatal(err)
		}
	}
	// Stored: the single matches, the Ao5 is 0.01 s off (the rounding edge),
	// and an Ao12 is set that the history can't give.
	if err := c.UpsertUserStat(ctx, alice.ID, puzzle.Cube3, solve.PersonalBests{Single: cs(900), Ao5: cs(1101), Ao12: cs(100)}); err != nil {
		t.Fatal(err)
	}
	// Bob: a 2x2 solve but no user_stats row at all.
	if _, err := c.InsertSolveTime(ctx, bob.ID, puzzle.Cube2, solve.Attempt{Raw: 5 * time.Second, At: day}); err != nil {
		t.Fatal(err)
	}

	res, err := parity(ctx, pool, c)
	if err != nil {
		t.Fatal(err)
	}
	if res.Pairs != 2 || len(res.Mismatches) != 3 {
		t.Fatalf("parity = %d pairs, mismatches %+v; want 2 pairs, 3 mismatches", res.Pairs, res.Mismatches)
	}
	edges := 0
	for _, m := range res.Mismatches {
		if m.roundingEdge() {
			edges++
			if m.UserID != alice.ID || m.Best != "ao5" {
				t.Errorf("rounding edge = %+v, want alice's ao5", m)
			}
		}
	}
	if edges != 1 {
		t.Errorf("%d rounding edges, want 1", edges)
	}

	var csv strings.Builder
	if err := res.writeCSV(&csv); err != nil {
		t.Fatal(err)
	}
	wantCSV := "user_id,puzzle,best,stored,computed,diff_cs,note\n" +
		"1,3x3,ao5,11.01,11.00,-1,rounding edge\n" +
		"1,3x3,ao12,1.00,,,\n" +
		"2,2x2,single,,5.00,,\n"
	if csv.String() != wantCSV {
		t.Errorf("CSV =\n%s\nwant\n%s", csv.String(), wantCSV)
	}
	if s := res.summary(); !strings.Contains(s, "2 user/puzzle pairs compared, 3 bests differ (single 1, ao5 1, ao12 1), 1 of them") {
		t.Errorf("summary = %q", s)
	}
}
