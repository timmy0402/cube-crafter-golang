package discord

import (
	"encoding/json/jsontext"
	"testing"
)

func TestDecodeInteraction(t *testing.T) {
	tests := []struct {
		name      string
		data      string
		wantUser  User
		wantGuild int64
	}{
		{
			name: "guild: user from member",
			data: `{
				"id": "1100", "application_id": "1200", "type": 2, "token": "tok",
				"guild_id": "1300", "channel_id": "1400", "locale": "en-US",
				"member": {"user": {"id": "1500", "username": "cuber", "global_name": "Cuber"}, "roles": []},
				"data": {"id": "1600", "name": "help", "type": 1}
			}`,
			wantUser:  User{ID: 1500, Username: "cuber", GlobalName: "Cuber"},
			wantGuild: 1300,
		},
		{
			name: "DM: user at the top level, no guild",
			data: `{
				"id": "1100", "application_id": "1200", "type": 2, "token": "tok",
				"channel_id": "1400", "locale": "en-US",
				"user": {"id": "1500", "username": "cuber", "global_name": null},
				"data": {"id": "1600", "name": "help", "type": 1}
			}`,
			wantUser: User{ID: 1500, Username: "cuber"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := DecodeInteraction(jsontext.Value(tt.data))
			if err != nil {
				t.Fatal(err)
			}
			if got.ID != 1100 || got.ApplicationID != 1200 || got.Type != InteractionApplicationCommand ||
				got.Token != "tok" || got.ChannelID != 1400 || got.Locale != "en-US" {
				t.Errorf("interaction = %+v, want ids 1100/1200, type 2, token tok, channel 1400, locale en-US", got)
			}
			if got.GuildID != tt.wantGuild {
				t.Errorf("GuildID = %d, want %d", got.GuildID, tt.wantGuild)
			}
			if got.User != tt.wantUser {
				t.Errorf("User = %+v, want %+v", got.User, tt.wantUser)
			}
			if got.Data.ID != 1600 || got.Data.Name != "help" || got.Data.Type != CommandChatInput || got.Data.Options != nil {
				t.Errorf("Data = %+v, want command 1600 help, type 1, no options", got.Data)
			}
		})
	}
}

func TestDecodeInteractionSubcommandOptions(t *testing.T) {
	data := `{
		"id": "1", "type": 2, "token": "tok",
		"user": {"id": "2", "username": "cuber"},
		"data": {"id": "3", "name": "reminder", "type": 1, "options": [
			{"name": "set", "type": 1, "options": [
				{"name": "time", "type": 3, "value": "07:30"},
				{"name": "count", "type": 4, "value": 5}
			]}
		]}
	}`
	got, err := DecodeInteraction(jsontext.Value(data))
	if err != nil {
		t.Fatal(err)
	}
	opts := got.Data.Options
	if len(opts) != 1 || opts[0].Name != "set" || opts[0].Type != OptionSubCommand || opts[0].Value != nil {
		t.Fatalf("Options = %+v, want one subcommand set with no value", opts)
	}
	sub := opts[0].Options
	if len(sub) != 2 ||
		sub[0].Name != "time" || sub[0].Type != OptionString || string(sub[0].Value) != `"07:30"` ||
		sub[1].Name != "count" || sub[1].Type != OptionInteger || string(sub[1].Value) != `5` {
		t.Fatalf("subcommand options = %+v, want time \"07:30\" and count 5", sub)
	}
}

func TestDecodeInteractionErrors(t *testing.T) {
	tests := []struct {
		name string
		data string
	}{
		{"not JSON", `{"id":`},
		{"no token", `{"id": "1", "type": 2}`},
		{"no id", `{"type": 2, "token": "tok"}`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := DecodeInteraction(jsontext.Value(tt.data)); err == nil {
				t.Fatal("DecodeInteraction = nil error, want one")
			}
		})
	}
}
