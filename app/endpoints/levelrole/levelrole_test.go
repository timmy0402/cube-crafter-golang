package levelrole

import (
	"bytes"
	"context"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"reflect"
	"strings"
	"testing"

	"cubecrafter/app/adapter/discord"
	"cubecrafter/app/adapter/discord/gateway"
	"cubecrafter/app/endpoints"
	"cubecrafter/app/usecase"
)

const (
	guildID = 100 // also the @everyone role's ID
	botID   = 900
)

// fakeService is one server's roles, and the bot's own.
type fakeService struct {
	roles   []discord.Role
	own     []int64
	err     error
	created string
}

func (f *fakeService) GuildRoles(context.Context, int64) ([]discord.Role, error) { return f.roles, nil }

func (f *fakeService) GuildMember(_ context.Context, _, userID int64) (usecase.GuildMember, error) {
	if userID != botID {
		return usecase.GuildMember{}, fmt.Errorf("asked for user %d, want the bot", userID)
	}
	return usecase.GuildMember{RoleIDs: f.own}, f.err
}

func (f *fakeService) CreateRole(_ context.Context, _ int64, name string) (int64, error) {
	f.created = name
	return 9, nil
}

func (f *fakeService) DeleteRole(context.Context, int64, int64) error { return nil }

func manager(s *fakeService) Manager {
	return Manager{Service: s, BotID: func() int64 { return botID }}
}

func TestManagerGuildRoles(t *testing.T) {
	const manage, admin = discord.PermissionManageRoles, discord.PermissionAdministrator
	role := func(id int64, position int, p discord.Permissions) discord.Role {
		return discord.Role{ID: id, Position: position, Permissions: p}
	}
	tests := []struct {
		name  string
		roles []discord.Role
		own   []int64
		can   bool
		below map[int64]bool
	}{
		{"its role is in the middle", []discord.Role{role(guildID, 0, 0), role(201, 1, 0), role(202, 2, manage), role(203, 3, 0)}, []int64{202},
			true, map[int64]bool{guildID: true, 201: true, 202: false, 203: false}},
		{"the highest of its roles counts", []discord.Role{role(guildID, 0, 0), role(201, 1, manage), role(202, 2, 0), role(203, 3, 0)}, []int64{201, 203},
			true, map[int64]bool{guildID: true, 201: true, 202: true, 203: false}},
		{"administrator", []discord.Role{role(guildID, 0, 0), role(202, 2, admin)}, []int64{202},
			true, map[int64]bool{guildID: true, 202: false}},
		{"@everyone may manage roles", []discord.Role{role(guildID, 0, manage), role(202, 2, 0)}, []int64{202},
			true, map[int64]bool{guildID: true, 202: false}},
		{"only another role may", []discord.Role{role(guildID, 0, 0), role(201, 1, manage), role(202, 2, 0)}, []int64{202},
			false, map[int64]bool{guildID: true, 201: true, 202: false}},
		{"no role of its own", []discord.Role{role(guildID, 0, 0), role(201, 1, 0)}, nil,
			false, map[int64]bool{guildID: false, 201: false}},
		{"the same position: the newer role is lower", []discord.Role{role(guildID, 0, 0), role(202, 1, manage), role(201, 1, 0), role(203, 1, 0)}, []int64{202},
			true, map[int64]bool{guildID: true, 201: false, 202: false, 203: true}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := manager(&fakeService{roles: tt.roles, own: tt.own}).GuildRoles(t.Context(), guildID)
			if err != nil {
				t.Fatal(err)
			}
			if got.CanManage != tt.can || !maps.Equal(got.Below, tt.below) {
				t.Errorf("GuildRoles = %+v, want can manage %v, below %v", got, tt.can, tt.below)
			}
		})
	}
}

func TestManagerGuildRolesFails(t *testing.T) {
	outage := errors.New("discord: 503")
	if _, err := manager(&fakeService{err: outage}).GuildRoles(t.Context(), guildID); !errors.Is(err, outage) {
		t.Errorf("err = %v, want %v", err, outage)
	}
}

func TestManagerNamesRoles(t *testing.T) {
	s := &fakeService{}
	if id, err := manager(s).CreateLevelRole(t.Context(), guildID, 20); err != nil || id != 9 || s.created != "Sub-20" {
		t.Errorf("CreateLevelRole = %d, %v, named %q; want role 9 named Sub-20", id, err, s.created)
	}
}

type fakeSync struct {
	res usecase.SyncLevelRolesResult
	err error
	got usecase.SyncLevelRolesInput
}

func (f *fakeSync) Execute(_ context.Context, in usecase.SyncLevelRolesInput) (usecase.SyncLevelRolesResult, error) {
	f.got = in
	return f.res, f.err
}

type noReplies struct{}

func (noReplies) RespondInteraction(context.Context, int64, string, discord.InteractionCallbackRequest) error {
	return nil
}
func (noReplies) EditOriginalResponse(context.Context, int64, string, discord.MessageRequest) error {
	return nil
}
func (noReplies) SendFollowup(context.Context, int64, string, discord.MessageRequest) error {
	return nil
}

// What a check did reaches the log, and only what it did: a check that made no
// call logs nothing.
func TestCheckLogs(t *testing.T) {
	tests := []struct {
		name string
		sync fakeSync
		want []string // the start of each line
	}{
		{"nothing to do", fakeSync{}, nil},
		{"updated", fakeSync{res: usecase.SyncLevelRolesResult{Updated: 2, Waiting: 1, Calls: 5}},
			[]string{`level=INFO msg="level roles: checked" user=500 updated=2 waiting=1 failed=0 left=0 calls=5`}},
		{"one server failed", fakeSync{res: usecase.SyncLevelRolesResult{Failed: []error{errors.New("server 2: discord: 403")}, Calls: 1}}, []string{
			`level=WARN msg="level roles: server failed, the next check tries it again" user=500 err="server 2: discord: 403"`,
			`level=INFO msg="level roles: checked" user=500 updated=0 waiting=0 failed=1 left=0 calls=1`}},
		{"halted", fakeSync{res: usecase.SyncLevelRolesResult{Halted: usecase.ErrRateLimited, Left: 3}},
			[]string{`level=WARN msg="level roles: check stopped early, the next one does the rest" user=500 err=`}},
		{"shutdown", fakeSync{res: usecase.SyncLevelRolesResult{Halted: usecase.ErrLevelRolesStopped, Left: 3}},
			[]string{`level=INFO msg="level roles: check stopped for shutdown" user=500 left=3`}},
		{"the read failed", fakeSync{err: errors.New("postgres: down")},
			[]string{`level=WARN msg="level roles: check failed" user=500 err="postgres: down"`}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var buf bytes.Buffer
			log := slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{ReplaceAttr: func(_ []string, a slog.Attr) slog.Attr {
				if a.Key == slog.TimeKey {
					return slog.Attr{}
				}
				return a
			}}))
			check := NewCheck(&tt.sync, log)
			r := endpoints.NewRouter(noReplies{}, slog.New(slog.DiscardHandler))
			r.Command("time", func(ctx context.Context, in *discord.Interaction) (*discord.InteractionCallbackRequest, error) {
				check.AfterReply(ctx, in)
				if tt.sync.got.DiscordID != 0 {
					t.Error("the check ran before the reply")
				}
				return &discord.InteractionCallbackRequest{Type: discord.CallbackChannelMessage, Data: &discord.MessageRequest{Content: "hi"}}, nil
			})
			r.HandleEvent(t.Context(), gateway.Event{Type: "INTERACTION_CREATE", Data: jsontext.Value(`{
				"id": "1", "application_id": "2", "type": 2, "token": "tok", "guild_id": "100",
				"member": {"user": {"id": "500", "username": "cuber"}, "roles": ["7"]},
				"data": {"id": "3", "name": "time", "type": 1}}`)})

			if want := (usecase.SyncLevelRolesInput{DiscordID: 500, GuildID: guildID, RoleIDs: []int64{7}}); !reflect.DeepEqual(tt.sync.got, want) {
				t.Errorf("checked %+v, want %+v", tt.sync.got, want)
			}
			var lines []string
			for line := range strings.Lines(buf.String()) {
				lines = append(lines, line)
			}
			if len(lines) != len(tt.want) {
				t.Fatalf("logged %q, want %d lines", lines, len(tt.want))
			}
			for i, w := range tt.want {
				if !strings.HasPrefix(lines[i], w) {
					t.Errorf("line %d = %q, want it to start %q", i, lines[i], w)
				}
			}
		})
	}
}

// A handler without a Check, such as in a test, does nothing more.
func TestNilCheck(t *testing.T) {
	var c *Check
	c.AfterReply(t.Context(), &discord.Interaction{})
}
