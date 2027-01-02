package usecase

import (
	"errors"
	"maps"
	"slices"
	"sync"
	"testing"

	"cubecrafter/app/domain/level"
)

// levelGuild is the server the level role tests set up.
const levelGuild = 300

// everyRole is a server's stored roles with one for every level, from the ID
// first on, slowest level first.
func everyRole(first int64) map[level.Level]int64 {
	roles := make(map[level.Level]int64)
	for i, l := range level.All() {
		roles[l] = first + int64(i)
	}
	return roles
}

// inDiscord is Below for these stored roles, all under the bot's.
func inDiscord(stored map[level.Level]int64) map[int64]bool {
	below := make(map[int64]bool)
	for _, id := range stored {
		below[id] = true
	}
	return below
}

func newEnable(stored map[level.Level]int64, m *fakeLevelRoleManager) (*EnableLevelRoles, *fakeLevelRoleRepo) {
	repo := &fakeLevelRoleRepo{guilds: map[int64]map[level.Level]int64{levelGuild: maps.Clone(stored)}}
	return NewEnableLevelRoles(repo, m, &sync.Mutex{}, func(int64) {}), repo
}

// wantUsable checks that the server has a role for every level, stored under
// the ID it has in Discord.
func wantUsable(t *testing.T, repo *fakeLevelRoleRepo, m *fakeLevelRoleManager) {
	t.Helper()
	for _, l := range level.All() {
		if id := repo.guilds[levelGuild][l]; !m.below[id] {
			t.Errorf("sub-%d is stored as role %d, which Discord doesn't have", l, id)
		}
	}
	if stored, exist := len(repo.guilds[levelGuild]), len(m.below); stored != exist {
		t.Errorf("%d roles stored and %d in Discord, want the same", stored, exist)
	}
}

func TestEnableLevelRolesFirstTime(t *testing.T) {
	m := &fakeLevelRoleManager{below: map[int64]bool{}, lastID: 900}
	uc, repo := newEnable(nil, m)
	res, err := uc.Execute(t.Context(), levelGuild)
	if err != nil {
		t.Fatal(err)
	}
	if res.Created != len(level.All()) || len(res.TooHigh) != 0 {
		t.Errorf("result = %+v, want every role created and none too high", res)
	}
	fastestFirst := level.All()
	slices.Reverse(fastestFirst)
	if !slices.Equal(m.created, fastestFirst) {
		t.Errorf("created %v, want %v", m.created, fastestFirst)
	}
	wantUsable(t, repo, m)
}

// Turning on a server that is on only creates what an admin deleted.
func TestEnableLevelRolesRepairs(t *testing.T) {
	stored := everyRole(1)
	m := &fakeLevelRoleManager{below: inDiscord(stored), lastID: 900}
	delete(m.below, stored[20])
	delete(m.below, stored[7])
	uc, repo := newEnable(stored, m)
	res, err := uc.Execute(t.Context(), levelGuild)
	if err != nil {
		t.Fatal(err)
	}
	if want := []level.Level{7, 20}; res.Created != 2 || !slices.Equal(m.created, want) {
		t.Errorf("created %v (%d in the result), want %v", m.created, res.Created, want)
	}
	wantUsable(t, repo, m)

	// Again, with nothing missing.
	if res, err := uc.Execute(t.Context(), levelGuild); err != nil || res.Created != 0 || m.changes != 2 {
		t.Errorf("a second run = %+v, %v with %d changes in all; want nothing more created", res, err, m.changes)
	}
}

// Without the permission nothing is asked of Discord that it would refuse.
func TestEnableLevelRolesNoPermission(t *testing.T) {
	for name, stored := range map[string]map[level.Level]int64{"off": nil, "already on": everyRole(1)} {
		m := &fakeLevelRoleManager{noPermission: true, below: inDiscord(stored)}
		uc, _ := newEnable(stored, m)
		if _, err := uc.Execute(t.Context(), levelGuild); !errors.Is(err, ErrMissingPermission) {
			t.Errorf("%s: err = %v, want ErrMissingPermission", name, err)
		}
		if m.changes != 0 {
			t.Errorf("%s: %d changes asked for, want none", name, m.changes)
		}
	}
}

// A run that fails halfway keeps what it created, and the next one finishes.
func TestEnableLevelRolesResumes(t *testing.T) {
	m := &fakeLevelRoleManager{below: map[int64]bool{}, lastID: 900, failAt: 5, failWith: ErrTooManyRoles}
	uc, repo := newEnable(nil, m)
	res, err := uc.Execute(t.Context(), levelGuild)
	if !errors.Is(err, ErrTooManyRoles) || res.Created != 4 {
		t.Fatalf("Execute = %+v, %v; want 4 created, then ErrTooManyRoles", res, err)
	}
	res, err = uc.Execute(t.Context(), levelGuild)
	if err != nil || res.Created != len(level.All())-4 {
		t.Fatalf("second run = %+v, %v; want the other %d created", res, err, len(level.All())-4)
	}
	wantUsable(t, repo, m)
}

// A role that can't be stored is deleted again: nothing would know it.
func TestEnableLevelRolesStoreFails(t *testing.T) {
	broken := errors.New("postgres: connection reset")
	m := &fakeLevelRoleManager{below: map[int64]bool{}, lastID: 900}
	uc, repo := newEnable(nil, m)
	repo.upsertErr = broken
	res, err := uc.Execute(t.Context(), levelGuild)
	if !errors.Is(err, broken) || res.Created != 0 {
		t.Errorf("Execute = %+v, %v; want none created and the store's error", res, err)
	}
	if len(m.created) != 1 || len(m.below) != 0 {
		t.Errorf("created %v and left %v in Discord, want one created and deleted again", m.created, m.below)
	}
}

// Once a server is set up the check may use it again, and not before.
func TestEnableLevelRolesReady(t *testing.T) {
	var ready []int64
	m := &fakeLevelRoleManager{below: map[int64]bool{}, noPermission: true}
	repo := &fakeLevelRoleRepo{guilds: map[int64]map[level.Level]int64{}}
	uc := NewEnableLevelRoles(repo, m, &sync.Mutex{}, func(guildID int64) { ready = append(ready, guildID) })
	if _, err := uc.Execute(t.Context(), levelGuild); err == nil || len(ready) != 0 {
		t.Fatalf("without the permission: err %v, ready %v; want an error and nothing ready", err, ready)
	}
	m.noPermission = false
	if _, err := uc.Execute(t.Context(), levelGuild); err != nil || !slices.Equal(ready, []int64{levelGuild}) {
		t.Errorf("set up: err %v, ready %v; want server %d", err, ready, levelGuild)
	}
}

func TestEnableLevelRolesTooHigh(t *testing.T) {
	stored := everyRole(1)
	m := &fakeLevelRoleManager{below: inDiscord(stored)}
	m.below[stored[15]], m.below[stored[30]] = false, false
	uc, _ := newEnable(stored, m)
	res, err := uc.Execute(t.Context(), levelGuild)
	if want := []level.Level{30, 15}; err != nil || !slices.Equal(res.TooHigh, want) {
		t.Errorf("Execute = %+v, %v; want %v too high", res, err, want)
	}
	if m.changes != 0 {
		t.Errorf("%d changes, want none: the roles exist", m.changes)
	}
}
