package command

import (
	"errors"
	"fmt"
	"log/slog"
	"reflect"
	"strings"
	"testing"

	"cubecrafter/app/adapter/discord"
	"cubecrafter/app/domain/level"
	"cubecrafter/app/domain/puzzle"
	"cubecrafter/app/domain/solve"
	"cubecrafter/app/endpoints/embed"
	"cubecrafter/app/endpoints/levelrole"
	"cubecrafter/app/usecase"
)

// Only members who may manage roles are offered the command, and no other
// command is limited.
func TestLevelRolesDefaultPermissions(t *testing.T) {
	for _, c := range All(Deps{}) {
		want := discord.Permissions(0)
		if c.Definition.Name == "level_roles" {
			want = discord.PermissionManageRoles
		}
		if got := c.Definition.DefaultMemberPermissions; got != want {
			t.Errorf("/%s: default permissions %d, want %d", c.Definition.Name, got, want)
		}
	}
}

// routeLevelRoles uses a subcommand of /level_roles in server testGuildID.
func routeLevelRoles(t *testing.T, sub string, on *fakeEnableLevelRoles, off *fakeDisableLevelRoles) *recordingResponder {
	t.Helper()
	return route(t, manageLevelRoles(on, off), fmt.Sprintf(`[{"name": %q, "type": 1, "options": []}]`, sub))
}

// wantPrivate checks that the router deferred privately, then sent one line of
// text, and returns it.
func wantPrivate(t *testing.T, rr *recordingResponder) string {
	t.Helper()
	rr.wantCalls(t, "callback 5", "edit")
	if d := rr.callbacks[0].Data; d == nil || d.Flags&discord.MessageFlagEphemeral == 0 {
		t.Error("the deferral is public, want it private")
	}
	return rr.onlyEdit(t).Content
}

func TestLevelRolesOn(t *testing.T) {
	tests := []struct {
		name    string
		uc      fakeEnableLevelRoles
		want    []string // parts of the reply
		without string
	}{
		{"first time", fakeEnableLevelRoles{res: usecase.EnableLevelRolesResult{Created: 13}},
			[]string{"Level roles are on. I created 13 roles.", "`/personal_bests`", "don't give these roles any permissions"}, "can't"},
		{"nothing missing", fakeEnableLevelRoles{}, []string{"Level roles are on.\n"}, "created"},
		{"too high", fakeEnableLevelRoles{res: usecase.EnableLevelRolesResult{Created: 1, TooHigh: []level.Level{30, 15}}},
			[]string{"I created 1 role.", "aren't below my own:** Sub-30, Sub-15. Move my role above them"}, ""},
		{"no permission", fakeEnableLevelRoles{err: fmt.Errorf("discord: 403: %w", usecase.ErrMissingPermission)},
			[]string{embed.LevelRolesNoPermission}, ""},
		{"the server is full", fakeEnableLevelRoles{err: usecase.ErrTooManyRoles},
			[]string{"I can't create the level roles. Delete roles you don't need"}, ""},
		{"full halfway", fakeEnableLevelRoles{res: usecase.EnableLevelRolesResult{Created: 4}, err: usecase.ErrTooManyRoles},
			[]string{"I can't create the rest. I created 4 roles."}, ""},
		{"any other failure", fakeEnableLevelRoles{err: errors.New("discord: 503")}, []string{embed.CommandFailed}, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := wantPrivate(t, routeLevelRoles(t, "on", &tt.uc, nil))
			for _, w := range tt.want {
				if !strings.Contains(got, w) {
					t.Errorf("reply = %q, want it to say %q", got, w)
				}
			}
			if tt.without != "" && strings.Contains(got, tt.without) {
				t.Errorf("reply = %q, want nothing about %q", got, tt.without)
			}
			if tt.uc.gotGuild != testGuildID {
				t.Errorf("set up server %d, want %d", tt.uc.gotGuild, testGuildID)
			}
		})
	}
}

// The longest reply fits in a message.
func TestLevelRolesOnFits(t *testing.T) {
	if n := len(embed.LevelRolesOn(13, level.All())); n > 2000 {
		t.Errorf("reply has %d bytes, want at most 2,000", n)
	}
}

func TestLevelRolesOff(t *testing.T) {
	tests := []struct {
		name string
		uc   fakeDisableLevelRoles
		want string
	}{
		{"on", fakeDisableLevelRoles{res: usecase.DisableLevelRolesResult{WasOn: true, Deleted: 13}}, "Level roles are off. I deleted 13 roles."},
		{"some left", fakeDisableLevelRoles{res: usecase.DisableLevelRolesResult{WasOn: true, Deleted: 11, Left: []level.Level{30, 20}}},
			"Level roles are off. I deleted 11 roles.\n\n**I may not delete these roles:** Sub-30, Sub-20. You can delete them in Server Settings > Roles."},
		{"off already", fakeDisableLevelRoles{}, embed.LevelRolesAlreadyOff},
		{"a failure", fakeDisableLevelRoles{err: errors.New("discord: 503")}, embed.CommandFailed},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := wantPrivate(t, routeLevelRoles(t, "off", nil, &tt.uc)); got != tt.want {
				t.Errorf("reply = %q, want %q", got, tt.want)
			}
			if tt.uc.gotGuild != testGuildID {
				t.Errorf("turned off server %d, want %d", tt.uc.gotGuild, testGuildID)
			}
		})
	}
}

// A DM has no roles: refused before anything runs.
func TestLevelRolesInDM(t *testing.T) {
	on, off := &fakeEnableLevelRoles{}, &fakeDisableLevelRoles{}
	c := manageLevelRoles(on, off)
	for sub, h := range c.Subcommands {
		reply, err := h(t.Context(), commandIn("level_roles"))
		if err != nil {
			t.Fatal(err)
		}
		wantText(t, reply.Data, embed.GuildOnly, true)
		if on.calls+off.calls != 0 {
			t.Errorf("%s ran in a DM", sub)
		}
	}
}

// The commands that change or show the 3x3 level have the level roles checked
// after a success, in a server and in a DM. A failing check changes nothing
// about the reply.
func TestCommandsCheckLevelRoles(t *testing.T) {
	registered := usecase.PersonalBestsResult{Registered: true, Bests: solve.PersonalBests{Ao12: new(cs(1950))}}
	id := `[{"name": "timeid", "type": 4, "value": 42}]`
	adjust := `[{"name": "timeid", "type": 4, "value": 42}, {"name": "operation", "type": 3, "value": "dnf"}]`
	refused := usecase.ErrNotYourSolve
	tests := []struct {
		name    string
		command func(*levelrole.Check) Command
		options string
		want    bool
	}{
		{"delete", func(c *levelrole.Check) Command { return deleteTime(&fakeDeleteSolve{}, c) }, id, true},
		{"delete refused", func(c *levelrole.Check) Command { return deleteTime(&fakeDeleteSolve{err: refused}, c) }, id, false},
		{"adjust", func(c *levelrole.Check) Command { return adjustTime(&fakeAdjustSolve{}, c) }, adjust, true},
		{"adjust refused", func(c *levelrole.Check) Command { return adjustTime(&fakeAdjustSolve{err: refused}, c) }, adjust, false},
		{"bests, 3x3", func(c *levelrole.Check) Command { return personalBests(&fakePersonalBests{res: registered}, c) }, `[]`, true},
		{"bests, another puzzle", func(c *levelrole.Check) Command { return personalBests(&fakePersonalBests{res: registered}, c) },
			fmt.Sprintf(`[{"name": "puzzle", "type": 3, "value": %q}]`, puzzle.Cube4.Key()), false},
		{"bests, none", func(c *levelrole.Check) Command { return personalBests(&fakePersonalBests{}, c) }, `[]`, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			for place, member := range map[string]string{
				"server": `"guild_id": "300", "member": {"user": {"id": "500", "username": "cuber"}, "roles": ["7", "120"]}`,
				"DM":     `"user": {"id": "500", "username": "cuber"}`,
			} {
				roles := &fakeSyncLevelRoles{err: errors.New("postgres: connection reset")}
				c := tt.command(levelrole.NewCheck(roles, slog.New(slog.DiscardHandler)))
				rr := routeInteraction(t, c, fmt.Sprintf(`{"id": "100", "application_id": "200", "type": 2, "token": "tok", "channel_id": "400",
					%s, "data": {"id": "1", "name": %q, "type": 1, "options": %s}}`, member, c.Definition.Name, tt.options))

				rr.wantCalls(t, "callback 4")
				var want []usecase.SyncLevelRolesInput
				switch {
				case tt.want && place == "DM":
					want = []usecase.SyncLevelRolesInput{{DiscordID: testUserID}}
				case tt.want:
					want = []usecase.SyncLevelRolesInput{{DiscordID: testUserID, GuildID: testGuildID, RoleIDs: []int64{7, 120}}}
				}
				if !reflect.DeepEqual(roles.got, want) {
					t.Errorf("%s: checks = %+v, want %+v", place, roles.got, want)
				}
			}
		})
	}
}
