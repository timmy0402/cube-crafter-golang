package discord

import (
	"encoding/json/v2"
	"testing"
)

// Each component writes its own type, so a caller never sets it.
func TestComponentJSON(t *testing.T) {
	tests := []struct {
		name string
		c    ComponentRequest
		want string
	}{
		{
			"button",
			ButtonRequest{Style: ButtonSuccess, Label: "Start", CustomID: "timer/0a1b/start"},
			`{"type":2,"style":3,"label":"Start","custom_id":"timer/0a1b/start"}`,
		},
		{
			"disabled button with an emoji",
			ButtonRequest{Style: ButtonSecondary, Label: "Remind me daily", Emoji: &EmojiRequest{Name: "⏰"}, CustomID: "reminder/start", Disabled: true},
			`{"type":2,"style":2,"label":"Remind me daily","emoji":{"name":"⏰"},"custom_id":"reminder/start","disabled":true}`,
		},
		{
			"action row",
			ActionRowRequest{Components: []ComponentRequest{
				ButtonRequest{Style: ButtonSuccess, Label: "Start", CustomID: "a"},
				ButtonRequest{Style: ButtonDanger, Label: "Cancel", CustomID: "b"},
			}},
			`{"type":1,"components":[{"type":2,"style":3,"label":"Start","custom_id":"a"},{"type":2,"style":4,"label":"Cancel","custom_id":"b"}]}`,
		},
		{
			"select",
			StringSelectRequest{CustomID: "reminder/tz", Placeholder: "Pick your timezone", Options: []SelectOptionRequest{
				{Label: "UTC", Value: "UTC"},
				{Label: "Other (type custom IANA)...", Value: "__other__", Description: "Use this if your timezone isn't listed"},
			}},
			`{"type":3,"custom_id":"reminder/tz","options":[{"label":"UTC","value":"UTC"},{"label":"Other (type custom IANA)...","value":"__other__","description":"Use this if your timezone isn't listed"}],"placeholder":"Pick your timezone"}`,
		},
		{
			"label holding a text input",
			LabelRequest{Label: "Time (24h, HH:MM)", Component: TextInputRequest{
				CustomID: "time", Style: TextInputShort, Placeholder: "09:00", MinLength: 4, MaxLength: 5, Required: true,
			}},
			`{"type":18,"label":"Time (24h, HH:MM)","component":{"type":4,"custom_id":"time","style":1,"placeholder":"09:00","min_length":4,"max_length":5,"required":true}}`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := json.Marshal(tt.c)
			if err != nil {
				t.Fatal(err)
			}
			if string(got) != tt.want {
				t.Errorf("JSON = %s\nwant   %s", got, tt.want)
			}
		})
	}
}
