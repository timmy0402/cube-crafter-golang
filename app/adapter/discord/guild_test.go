package discord

import (
	"encoding/json/jsontext"
	"reflect"
	"testing"
)

func TestDecodeGuildCreate(t *testing.T) {
	// A GUILD_CREATE trimmed to a few of its many fields, with Discord's
	// string snowflakes and permission bit sets.
	data := jsontext.Value(`{
		"id": "100", "name": "Cube Club", "owner_id": "1", "system_channel_id": "10",
		"member_count": 42, "joined_at": "2026-12-19T00:00:00Z", "large": false,
		"roles": [
			{"id": "100", "name": "@everyone", "permissions": "1024"},
			{"id": "200", "name": "Bots", "permissions": "18432", "color": 0, "position": 3}
		],
		"channels": [
			{"id": "10", "type": 0, "name": "general", "position": 0, "permission_overwrites": [
				{"id": "100", "type": 0, "allow": "0", "deny": "2048"},
				{"id": "900", "type": 1, "allow": "2048", "deny": "0"}
			]},
			{"id": "11", "type": 2, "name": "voice", "position": 1, "permission_overwrites": []}
		],
		"members": [
			{"user": {"id": "900", "username": "Cube Crafter", "bot": true}, "roles": ["200"], "joined_at": "2026-12-19T00:00:00Z"}
		]
	}`)

	got, err := DecodeGuildCreate(data)
	if err != nil {
		t.Fatal(err)
	}
	want := GuildCreate{
		ID: 100, Name: "Cube Club", OwnerID: 1, SystemChannelID: 10,
		Roles: []Role{{ID: 100, Permissions: PermissionViewChannel}, {ID: 200, Permissions: PermissionSendMessages | PermissionEmbedLinks, Position: 3}},
		Channels: []Channel{
			{ID: 10, Type: ChannelGuildText, Position: 0, Overwrites: []PermissionOverwrite{
				{ID: 100, Type: OverwriteRole, Deny: PermissionSendMessages},
				{ID: 900, Type: OverwriteMember, Allow: PermissionSendMessages},
			}},
			{ID: 11, Type: 2, Position: 1},
		},
		Members: []Member{{UserID: 900, Roles: []int64{200}}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("DecodeGuildCreate =\n%+v\nwant\n%+v", got, want)
	}
}

func TestDecodeGuildCreateNoSystemChannel(t *testing.T) {
	got, err := DecodeGuildCreate(jsontext.Value(`{"id": "100", "owner_id": "1", "system_channel_id": null}`))
	if err != nil {
		t.Fatal(err)
	}
	if got.SystemChannelID != 0 {
		t.Fatalf("SystemChannelID = %d, want 0 for null", got.SystemChannelID)
	}
}

func TestDecodeGuildCreateRefuses(t *testing.T) {
	for name, data := range map[string]string{
		"not JSON":    `{`,
		"no id":       `{"name": "x"}`,
		"bad role ID": `{"id": "100", "members": [{"user": {"id": "900"}, "roles": ["abc"]}]}`,
	} {
		if _, err := DecodeGuildCreate(jsontext.Value(data)); err == nil {
			t.Errorf("%s: DecodeGuildCreate = nil error, want one", name)
		}
	}
}
