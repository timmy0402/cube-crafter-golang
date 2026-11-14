package postgres

import (
	"sync"
	"testing"
)

func TestGetUser(t *testing.T) {
	c := newTestClient(t)

	if _, ok, err := c.GetUser(t.Context(), 42); err != nil || ok {
		t.Fatalf("GetUser on an empty table = ok %v, err %v; want ok false, err nil", ok, err)
	}

	created, err := c.EnsureUser(t.Context(), 42, "alice")
	if err != nil {
		t.Fatal(err)
	}
	got, ok, err := c.GetUser(t.Context(), 42)
	if err != nil || !ok {
		t.Fatalf("GetUser = ok %v, err %v; want the user", ok, err)
	}
	if got != created {
		t.Fatalf("GetUser = %+v, want %+v", got, created)
	}
	if got.DiscordID != 42 || got.Username != "alice" || got.UserID == 0 || got.JoinDate.IsZero() {
		t.Fatalf("GetUser = %+v, want discord_id 42, username alice, and a user_id and join_date", got)
	}
}

func TestEnsureUserUpdatesName(t *testing.T) {
	c := newTestClient(t)

	first, err := c.EnsureUser(t.Context(), 42, "alice")
	if err != nil {
		t.Fatal(err)
	}
	second, err := c.EnsureUser(t.Context(), 42, "alice2")
	if err != nil {
		t.Fatal(err)
	}
	if second.UserID != first.UserID || second.Username != "alice2" {
		t.Fatalf("second EnsureUser = %+v, want user_id %d renamed to alice2", second, first.UserID)
	}
	if n := count(t, c, "users"); n != 1 {
		t.Fatalf("users has %d rows, want 1", n)
	}
}

// TestEnsureUserConcurrent is the race the Python bot lost: many first-time
// commands from one user at once must create exactly one row.
func TestEnsureUserConcurrent(t *testing.T) {
	c := newTestClient(t)

	const n = 50
	ids := make([]int64, n)
	errs := make([]error, n)
	var wg sync.WaitGroup
	for i := range n {
		wg.Go(func() {
			u, err := c.EnsureUser(t.Context(), 42, "alice")
			ids[i], errs[i] = u.UserID, err
		})
	}
	wg.Wait()

	for i := range n {
		if errs[i] != nil {
			t.Fatalf("EnsureUser %d: %v", i, errs[i])
		}
		if ids[i] != ids[0] {
			t.Fatalf("EnsureUser returned user_id %d and %d, want one id", ids[0], ids[i])
		}
	}
	if got := count(t, c, "users"); got != 1 {
		t.Fatalf("users has %d rows, want 1", got)
	}
}

func TestGetUsersByDiscordIDs(t *testing.T) {
	c := newTestClient(t)

	for id, name := range map[int64]string{1: "a", 2: "b", 3: "c"} {
		if _, err := c.EnsureUser(t.Context(), id, name); err != nil {
			t.Fatal(err)
		}
	}
	got, err := c.GetUsersByDiscordIDs(t.Context(), []int64{1, 3, 99})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[1].Username != "a" || got[3].Username != "c" {
		t.Fatalf("GetUsersByDiscordIDs = %+v, want users 1 (a) and 3 (c) only", got)
	}
}
