package postgres

import (
	"maps"
	"testing"
	"time"

	"cubecrafter/app/domain/level"
	"cubecrafter/app/domain/puzzle"
	"cubecrafter/app/domain/solve"
	"cubecrafter/app/usecase"
)

// levelRoleState reads the state of a user and fails the test on an error.
func levelRoleState(t *testing.T, c *Client, discordID int64) usecase.LevelRoleState {
	t.Helper()
	s, err := c.GetLevelRoleState(t.Context(), discordID)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestLevelRoleState(t *testing.T) {
	c := newTestClient(t)
	ctx := t.Context()
	at := time.Date(2026, 12, 28, 12, 0, 0, 0, time.UTC)
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}

	amy, ben := newUser(t, c, 500), newUser(t, c, 501)
	if s := levelRoleState(t, c, 500); len(s.Servers) != 0 {
		t.Fatalf("with every server off: %+v, want no servers", s)
	}

	// Servers 1 to 3 are on, with their own roles.
	must(c.UpsertLevelRole(ctx, 1, 60, 160))
	must(c.UpsertLevelRole(ctx, 1, 20, 120))
	must(c.UpsertLevelRole(ctx, 2, 20, 220))
	must(c.UpsertLevelRole(ctx, 3, 20, 320))
	// Only the 3x3 counts.
	must(c.UpsertUserStat(ctx, amy, level.Puzzle, solve.PersonalBests{Ao12: new(centis(1950))}))
	must(c.UpsertUserStat(ctx, amy, puzzle.Cube4, solve.PersonalBests{Ao12: new(centis(5000))}))
	must(c.UpsertUserStat(ctx, ben, puzzle.Cube4, solve.PersonalBests{Ao12: new(centis(5000))}))
	// Amy has a role in server 1 and isn't in server 2; server 3 is new.
	must(c.UpsertLevelRoleMember(ctx, amy, 1, 160, at.Add(-time.Hour)))
	must(c.UpsertLevelRoleMember(ctx, amy, 1, 120, at)) // replaces it
	must(c.UpsertLevelRoleMember(ctx, amy, 2, 0, at))

	want := []usecase.LevelRoleServer{
		{GuildID: 1, Roles: map[level.Level]int64{60: 160, 20: 120}, Given: 120, Checked: at},
		{GuildID: 2, Roles: map[level.Level]int64{20: 220}, Checked: at},
		{GuildID: 3, Roles: map[level.Level]int64{20: 320}},
	}
	s := levelRoleState(t, c, 500)
	if s.UserID != amy || s.Ao12 == nil || *s.Ao12 != centis(1950) || len(s.Servers) != len(want) {
		t.Fatalf("amy's state = %+v (Ao12 %v), want user %d, 19.50 and %d servers", s, s.Ao12, amy, len(want))
	}
	for i, w := range want {
		got := s.Servers[i]
		if got.GuildID != w.GuildID || !maps.Equal(got.Roles, w.Roles) || got.Given != w.Given || !got.Checked.Equal(w.Checked) {
			t.Errorf("server %d = %+v, want %+v", i, got, w)
		}
	}

	// Another user sees the same servers and nothing of amy's.
	s = levelRoleState(t, c, 501)
	if s.UserID != ben || s.Ao12 != nil || len(s.Servers) != 3 {
		t.Fatalf("ben's state = %+v, want user %d, no Ao12 and 3 servers", s, ben)
	}
	for _, got := range s.Servers {
		if got.Given != 0 || !got.Checked.IsZero() {
			t.Errorf("ben in server %d = %+v, want nothing stored", got.GuildID, got)
		}
	}
	if s := levelRoleState(t, c, 999); len(s.Servers) != 0 {
		t.Errorf("a user with no row: %+v, want no servers", s)
	}
}

func TestLevelRoleMembersDeleted(t *testing.T) {
	c := newTestClient(t)
	ctx := t.Context()
	amy, ben := newUser(t, c, 500), newUser(t, c, 501)
	for g := range int64(2) {
		if err := c.UpsertLevelRole(ctx, g+1, 20, g+1); err != nil {
			t.Fatal(err)
		}
		for _, u := range []int64{amy, ben} {
			if err := c.UpsertLevelRoleMember(ctx, u, g+1, 0, time.Now()); err != nil {
				t.Fatal(err)
			}
		}
	}

	if err := c.DeleteLevelRoleMember(ctx, amy, 1); err != nil {
		t.Fatal(err)
	}
	if n := count(t, c, "level_role_members"); n != 3 {
		t.Fatalf("%d rows after deleting amy's in server 1, want 3", n)
	}
	if err := c.DeleteLevelRoleMembers(ctx, 1); err != nil {
		t.Fatal(err)
	}
	for _, id := range []int64{500, 501} {
		if s := levelRoleState(t, c, id); !s.Servers[0].Checked.IsZero() || s.Servers[1].Checked.IsZero() {
			t.Errorf("user %d after deleting server 1's: %+v, want only server 2's row", id, s.Servers)
		}
	}
}

// The mark keeps the role stored, makes a row for a user without one, and goes
// with the outcome.
func TestMarkLevelRoleMemberUnfinished(t *testing.T) {
	c := newTestClient(t)
	ctx := t.Context()
	at := time.Date(2026, 12, 28, 12, 0, 0, 0, time.UTC)
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	amy, _ := newUser(t, c, 500), newUser(t, c, 501)
	for g := range int64(3) {
		must(c.UpsertLevelRole(ctx, g+1, 20, (g+1)*100+20))
	}
	must(c.UpsertLevelRoleMember(ctx, amy, 1, 120, at))
	want := func(given int64, unfinished ...bool) {
		t.Helper()
		servers := levelRoleState(t, c, 500).Servers
		if s := servers[0]; s.Given != given || !s.Checked.Equal(at) {
			t.Errorf("server 1 = %+v, want role %d given at %v", s, given, at)
		}
		for i, u := range unfinished {
			if servers[i].Unfinished != u {
				t.Errorf("server %d unfinished: %v, want %v", i+1, servers[i].Unfinished, u)
			}
		}
	}
	want(120, false, false, false)

	must(c.MarkLevelRoleMemberUnfinished(ctx, amy, 1, at.Add(time.Hour)))
	must(c.MarkLevelRoleMemberUnfinished(ctx, amy, 2, at))
	want(120, true, true, false)
	for _, s := range levelRoleState(t, c, 501).Servers {
		if s.Unfinished {
			t.Errorf("another user in server %d is marked too", s.GuildID)
		}
	}

	must(c.UpsertLevelRoleMember(ctx, amy, 1, 120, at))
	must(c.DeleteLevelRoleMember(ctx, amy, 2))
	want(120, false, false, false)
}

// A check still running when a server turns level roles off stores nothing
// about its members any more.
func TestLevelRoleMemberServerOff(t *testing.T) {
	c := newTestClient(t)
	amy := newUser(t, c, 500)
	if err := c.UpsertLevelRoleMember(t.Context(), amy, 1, 0, time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := c.MarkLevelRoleMemberUnfinished(t.Context(), amy, 1, time.Now()); err != nil {
		t.Fatal(err)
	}
	if n := count(t, c, "level_role_members"); n != 0 {
		t.Errorf("%d rows for a server with level roles off, want none", n)
	}
}

// The one query that runs after every 3x3 solve, with as many servers on as
// the bot is in.
func TestLevelRoleStateManyServers(t *testing.T) {
	c := newTestClient(t)
	ctx := t.Context()
	const servers = 150
	amy := newUser(t, c, 500)
	var levels []int16
	for _, l := range level.All() {
		levels = append(levels, int16(l))
	}
	if _, err := c.db.Exec(ctx, `
		INSERT INTO level_roles (guild_id, level, role_id)
		SELECT g, l, g * 100 + l FROM generate_series(1, $1::bigint) g, unnest($2::smallint[]) l`, servers, levels); err != nil {
		t.Fatal(err)
	}
	if _, err := c.db.Exec(ctx, `
		INSERT INTO level_role_members (user_id, guild_id, checked_at)
		SELECT $1, g, now() FROM generate_series(1, $2::bigint) g`, amy, servers); err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	s := levelRoleState(t, c, 500)
	t.Logf("read %d servers in %v", len(s.Servers), time.Since(start))
	if len(s.Servers) != servers {
		t.Fatalf("%d servers, want %d", len(s.Servers), servers)
	}
	for _, got := range s.Servers {
		if len(got.Roles) != len(level.All()) || got.Roles[20] != got.GuildID*100+20 {
			t.Fatalf("server %d has roles %v, want its own %d", got.GuildID, got.Roles, len(level.All()))
		}
	}
}
