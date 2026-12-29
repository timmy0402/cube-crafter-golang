package postgres

import (
	"maps"
	"testing"

	"cubecrafter/app/domain/level"
)

func TestLevelRoles(t *testing.T) {
	c := newTestClient(t)
	const club, other = 100, 200
	wantRoles := func(when string, guildID int64, want map[level.Level]int64) {
		t.Helper()
		got, err := c.GetLevelRoles(t.Context(), guildID)
		if err != nil {
			t.Fatalf("%s: GetLevelRoles: %v", when, err)
		}
		if !maps.Equal(got, want) {
			t.Fatalf("%s: GetLevelRoles(%d) = %v, want %v", when, guildID, got, want)
		}
	}
	upsert := func(guildID int64, l level.Level, roleID int64) {
		t.Helper()
		if err := c.UpsertLevelRole(t.Context(), guildID, l, roleID); err != nil {
			t.Fatal(err)
		}
	}
	forget := func(guildID, roleID int64) {
		t.Helper()
		if err := c.DeleteLevelRole(t.Context(), guildID, roleID); err != nil {
			t.Fatal(err)
		}
	}

	wantRoles("off", club, nil)

	upsert(club, 60, 1)
	upsert(club, 20, 2)
	upsert(other, 20, 3)
	wantRoles("two levels", club, map[level.Level]int64{60: 1, 20: 2})
	wantRoles("another server is separate", other, map[level.Level]int64{20: 3})

	// A role created again replaces the one deleted in Discord.
	upsert(club, 20, 4)
	wantRoles("replaced", club, map[level.Level]int64{60: 1, 20: 4})

	forget(club, 3) // another server's role
	forget(club, 2) // replaced
	wantRoles("not this server's roles", club, map[level.Level]int64{60: 1, 20: 4})
	wantRoles("another server's role is kept", other, map[level.Level]int64{20: 3})

	forget(club, 4)
	wantRoles("one forgotten", club, map[level.Level]int64{60: 1})
}

// One role can't stand for two levels, or belong to two servers.
func TestUpsertLevelRoleTaken(t *testing.T) {
	c := newTestClient(t)
	if err := c.UpsertLevelRole(t.Context(), 100, 20, 1); err != nil {
		t.Fatal(err)
	}
	if err := c.UpsertLevelRole(t.Context(), 100, 15, 1); err == nil {
		t.Error("a second level for one role was stored, want an error")
	}
	if err := c.UpsertLevelRole(t.Context(), 200, 20, 1); err == nil {
		t.Error("one role in a second server was stored, want an error")
	}
}
