package discord

import (
	"encoding/json/jsontext"
	"maps"
	"slices"
	"testing"
)

func TestDecodeInteraction(t *testing.T) {
	tests := []struct {
		name      string
		data      string
		wantUser  User
		wantGuild int64
		wantRoles []int64
	}{
		{
			name: "guild: user from member",
			data: `{
				"id": "1100", "application_id": "1200", "type": 2, "token": "tok",
				"guild_id": "1300", "channel_id": "1400", "locale": "en-US",
				"member": {"user": {"id": "1500", "username": "cuber", "global_name": "Cuber"}, "roles": ["1700", "1701"]},
				"data": {"id": "1600", "name": "help", "type": 1}
			}`,
			wantUser:  User{ID: 1500, Username: "cuber", GlobalName: "Cuber"},
			wantGuild: 1300,
			wantRoles: []int64{1700, 1701},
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
			if !slices.Equal(got.MemberRoles, tt.wantRoles) {
				t.Errorf("MemberRoles = %v, want %v", got.MemberRoles, tt.wantRoles)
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

func TestCommandDataOptions(t *testing.T) {
	top := CommandData{Name: "adjust_time", Options: []CommandOption{
		{Name: "timeid", Type: OptionInteger, Value: jsontext.Value(`42`)},
		{Name: "operation", Type: OptionString, Value: jsontext.Value(`"plus2"`)},
	}}
	sub := CommandData{Name: "reminder", Options: []CommandOption{
		{Name: "set", Type: OptionSubCommand, Options: []CommandOption{
			{Name: "time", Type: OptionString, Value: jsontext.Value(`"07:30"`)},
		}},
	}}

	if v, ok, err := top.IntOption("timeid"); err != nil || !ok || v != 42 {
		t.Errorf("IntOption(timeid) = %d, %v, %v; want 42, true, nil", v, ok, err)
	}
	if v, ok, err := top.StringOption("operation"); err != nil || !ok || v != "plus2" {
		t.Errorf("StringOption(operation) = %q, %v, %v; want plus2, true, nil", v, ok, err)
	}
	if v, ok, err := sub.StringOption("time"); err != nil || !ok || v != "07:30" {
		t.Errorf("StringOption(time) under a subcommand = %q, %v, %v; want 07:30, true, nil", v, ok, err)
	}
	if _, ok, err := top.StringOption("puzzle"); err != nil || ok {
		t.Errorf("StringOption(puzzle), left out = %v, %v; want false, nil", ok, err)
	}
	if _, ok, err := (CommandData{}).IntOption("timeid"); err != nil || ok {
		t.Errorf("IntOption on a command with no options = %v, %v; want false, nil", ok, err)
	}
}

func TestCommandDataOptionWrongType(t *testing.T) {
	d := CommandData{Options: []CommandOption{
		{Name: "timeid", Type: OptionInteger, Value: jsontext.Value(`"42"`)},
		{Name: "operation", Type: OptionString, Value: jsontext.Value(`7`)},
		{Name: "big", Type: OptionNumber, Value: jsontext.Value(`1.5`)},
	}}
	if _, _, err := d.IntOption("timeid"); err == nil {
		t.Error("IntOption on a JSON string = nil error, want one")
	}
	if _, _, err := d.StringOption("operation"); err == nil {
		t.Error("StringOption on a JSON number = nil error, want one")
	}
	if _, _, err := d.IntOption("big"); err == nil {
		t.Error("IntOption on 1.5 = nil error, want one")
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

// A button click and a select choice carry the component's custom ID and, for
// a select, the values chosen.
func TestDecodeInteractionComponent(t *testing.T) {
	tests := []struct {
		name string
		data string
		want ComponentData
	}{
		{
			name: "button",
			data: `{"custom_id": "timer/0a1b/stop", "component_type": 2}`,
			want: ComponentData{CustomID: "timer/0a1b/stop", Type: ComponentButton},
		},
		{
			name: "select",
			data: `{"custom_id": "reminder/tz", "component_type": 3, "values": ["Europe/London"]}`,
			want: ComponentData{CustomID: "reminder/tz", Type: ComponentStringSelect, Values: []string{"Europe/London"}},
		},
		{
			// Discord's own button example: a component's "id" is a bare
			// integer, unlike a command's snowflake string.
			name: "button with a numeric id",
			data: `{"component_type": 2, "id": 2, "custom_id": "click_me"}`,
			want: ComponentData{CustomID: "click_me", Type: ComponentButton},
		},
		{
			name: "select with a numeric id",
			data: `{"component_type": 3, "id": 7, "custom_id": "reminder/tz", "values": ["UTC"]}`,
			want: ComponentData{CustomID: "reminder/tz", Type: ComponentStringSelect, Values: []string{"UTC"}},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := DecodeInteraction(jsontext.Value(`{
				"id": "1100", "application_id": "1200", "type": 3, "token": "tok",
				"guild_id": "1300", "channel_id": "1400",
				"member": {"user": {"id": "1500", "username": "cuber"}},
				"message": {"id": "1700", "content": "Click **Start** to begin timing."},
				"data": ` + tt.data + `
			}`))
			if err != nil {
				t.Fatal(err)
			}
			if got.Type != InteractionComponent || got.User.ID != 1500 {
				t.Errorf("interaction = %+v, want a component interaction from user 1500", got)
			}
			c := got.Component
			if c.CustomID != tt.want.CustomID || c.Type != tt.want.Type || !slices.Equal(c.Values, tt.want.Values) || c.Inputs != nil {
				t.Errorf("Component = %+v, want %+v", c, tt.want)
			}
		})
	}
}

// A modal's text inputs arrive inside Labels; the older layout put them in
// action rows. Both are read.
func TestDecodeInteractionModalSubmit(t *testing.T) {
	tests := []struct {
		name       string
		components string
	}{
		{"labels", `[
			{"type": 18, "id": 1, "component": {"type": 4, "id": 2, "custom_id": "time", "value": "09:00"}},
			{"type": 18, "id": 3, "component": {"type": 4, "id": 4, "custom_id": "tz", "value": "Asia/Tokyo"}}
		]`},
		{"action rows", `[
			{"type": 1, "components": [{"type": 4, "custom_id": "time", "value": "09:00"}]},
			{"type": 1, "components": [{"type": 4, "custom_id": "tz", "value": "Asia/Tokyo"}]}
		]`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := DecodeInteraction(jsontext.Value(`{
				"id": "1100", "application_id": "1200", "type": 5, "token": "tok",
				"user": {"id": "1500", "username": "cuber"},
				"data": {"custom_id": "reminder/custom", "components": ` + tt.components + `}
			}`))
			if err != nil {
				t.Fatal(err)
			}
			want := map[string]string{"time": "09:00", "tz": "Asia/Tokyo"}
			if got.Type != InteractionModalSubmit || got.Component.CustomID != "reminder/custom" || !maps.Equal(got.Component.Inputs, want) {
				t.Errorf("interaction type %d, Component = %+v, want a modal submit of reminder/custom with %v", got.Type, got.Component, want)
			}
		})
	}
}

// A slash command has no component data.
func TestDecodeInteractionCommandHasNoComponent(t *testing.T) {
	got, err := DecodeInteraction(jsontext.Value(`{
		"id": "1100", "type": 2, "token": "tok", "user": {"id": "1500"},
		"data": {"id": "1600", "name": "help", "type": 1}
	}`))
	if err != nil {
		t.Fatal(err)
	}
	if got.Component.CustomID != "" || got.Component.Type != 0 || got.Component.Values != nil || got.Component.Inputs != nil {
		t.Errorf("Component = %+v, want it empty", got.Component)
	}
}
