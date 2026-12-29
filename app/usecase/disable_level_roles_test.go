package usecase

import (
	"errors"
	"maps"
	"slices"
	"sync"
	"testing"

	"cubecrafter/app/domain/level"
)

func newDisable(stored map[level.Level]int64, m *fakeLevelRoleManager) (*DisableLevelRoles, *fakeLevelRoleRepo) {
	repo := &fakeLevelRoleRepo{guilds: map[int64]map[level.Level]int64{
		levelGuild: maps.Clone(stored),
		400:        everyRole(500), // another server, never touched
	}, marks: map[levelRoleKey]levelRoleMark{
		{1, levelGuild}: {roleID: 1}, {2, levelGuild}: {}, {1, 400}: {roleID: 500},
	}}
	return NewDisableLevelRoles(repo, m, &sync.Mutex{}), repo
}

func TestDisableLevelRoles(t *testing.T) {
	all := level.All()
	tests := []struct {
		name        string
		stored      map[level.Level]int64
		setup       func(m *fakeLevelRoleManager, stored map[level.Level]int64)
		wantOn      bool
		wantDeleted int
		wantLeft    []level.Level
	}{
		{name: "already off"},
		{name: "every role deleted", stored: everyRole(1), wantOn: true, wantDeleted: len(all)},
		{
			name: "one gone already", stored: everyRole(1),
			setup:  func(m *fakeLevelRoleManager, stored map[level.Level]int64) { delete(m.below, stored[20]) },
			wantOn: true, wantDeleted: len(all) - 1,
		},
		{
			name: "one deleted just before the bot gets to it", stored: everyRole(1),
			setup:  func(m *fakeLevelRoleManager, _ map[level.Level]int64) { m.failAt, m.failWith = 3, ErrUnknownRole },
			wantOn: true, wantDeleted: len(all) - 1,
		},
		{
			name: "one above the bot's role", stored: everyRole(1),
			setup:  func(m *fakeLevelRoleManager, stored map[level.Level]int64) { m.below[stored[20]] = false },
			wantOn: true, wantDeleted: len(all) - 1, wantLeft: []level.Level{20},
		},
		{
			name: "no permission", stored: everyRole(1),
			setup:  func(m *fakeLevelRoleManager, _ map[level.Level]int64) { m.noPermission = true },
			wantOn: true, wantLeft: all,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m := &fakeLevelRoleManager{below: inDiscord(tt.stored)}
			if tt.setup != nil {
				tt.setup(m, tt.stored)
			}
			uc, repo := newDisable(tt.stored, m)
			res, err := uc.Execute(t.Context(), levelGuild)
			if err != nil {
				t.Fatal(err)
			}
			if res.WasOn != tt.wantOn || res.Deleted != tt.wantDeleted || !slices.Equal(res.Left, tt.wantLeft) {
				t.Errorf("result = %+v, want on %v, %d deleted, %v left", res, tt.wantOn, tt.wantDeleted, tt.wantLeft)
			}
			if n := len(repo.guilds[levelGuild]); n != 0 {
				t.Errorf("%d roles still stored, want none: it is off", n)
			}
			if n := len(repo.guilds[400]); n != len(all) {
				t.Errorf("another server has %d roles stored, want its %d", n, len(all))
			}
			if want := (map[levelRoleKey]levelRoleMark{{1, 400}: {roleID: 500}}); !maps.Equal(repo.marks, want) {
				t.Errorf("stored about members: %v, want only the other server's %v", repo.marks, want)
			}
			if tt.wantDeleted == 0 && m.changes != 0 {
				t.Errorf("%d deletes asked for, want none", m.changes)
			}
		})
	}
}

// A failure keeps the roles not reached yet, so running it again finishes.
func TestDisableLevelRolesResumes(t *testing.T) {
	outage := errors.New("discord: 503")
	stored := everyRole(1)
	m := &fakeLevelRoleManager{below: inDiscord(stored), failAt: 5, failWith: outage}
	uc, repo := newDisable(stored, m)
	res, err := uc.Execute(t.Context(), levelGuild)
	if !errors.Is(err, outage) || res.Deleted != 4 {
		t.Fatalf("Execute = %+v, %v; want 4 deleted, then the outage", res, err)
	}
	if n := len(repo.guilds[levelGuild]); n != len(stored)-4 {
		t.Fatalf("%d roles still stored, want %d", n, len(stored)-4)
	}
	if _, err := uc.Execute(t.Context(), levelGuild); err != nil {
		t.Fatal(err)
	}
	if len(repo.guilds[levelGuild]) != 0 || len(m.below) != 0 {
		t.Errorf("after a second run %d stored and %d in Discord, want none", len(repo.guilds[levelGuild]), len(m.below))
	}
}
