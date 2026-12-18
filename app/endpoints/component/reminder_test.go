package component

import (
	"encoding/json/v2"
	"errors"
	"reflect"
	"testing"
	"unicode/utf8"

	"cubecrafter/app/adapter/discord"
	"cubecrafter/app/domain/reminder"
	"cubecrafter/app/endpoints/embed"
	"cubecrafter/app/usecase"
)

// The menu holds every listed zone, then "Other": 25 options, the most a menu
// can hold, within Discord's lengths.
func TestTimezonePicker(t *testing.T) {
	reply := TimezonePicker()
	if reply.Type != discord.CallbackChannelMessage || reply.Data == nil {
		t.Fatalf("reply = %+v, want a channel message", reply)
	}
	msg := reply.Data
	if msg.Content != "Pick your timezone:" || msg.Flags&discord.MessageFlagEphemeral == 0 {
		t.Errorf("content %q, flags %d; want %q, ephemeral", msg.Content, msg.Flags, "Pick your timezone:")
	}
	if len(msg.Components) != 1 {
		t.Fatalf("%d rows, want 1", len(msg.Components))
	}
	row, ok := msg.Components[0].(discord.ActionRowRequest)
	if !ok || len(row.Components) != 1 {
		t.Fatalf("row = %#v, want an action row with one menu", msg.Components[0])
	}
	menu, ok := row.Components[0].(discord.StringSelectRequest)
	if !ok {
		t.Fatalf("row holds %T, want a menu", row.Components[0])
	}
	if menu.CustomID != "reminder/tz" || menu.Placeholder != "Pick your timezone" {
		t.Errorf("menu %q, placeholder %q", menu.CustomID, menu.Placeholder)
	}
	if len(menu.Options) != 25 {
		t.Fatalf("%d options, want 25", len(menu.Options))
	}
	seen := make(map[string]bool)
	for _, o := range menu.Options {
		for _, s := range []string{o.Label, o.Value, o.Description} {
			if utf8.RuneCountInString(s) > 100 {
				t.Errorf("option %q: %q is over 100 characters", o.Value, s)
			}
		}
		if o.Label == "" || seen[o.Value] {
			t.Errorf("option %q: empty label or repeated value", o.Value)
		}
		seen[o.Value] = true
	}
	last := menu.Options[24]
	if last.Value != "__other__" || last.Label != "Other (type custom IANA)..." || last.Description != "Use this if your timezone isn't listed" {
		t.Errorf("last option = %+v, want Other", last)
	}
}

// Every listed zone is one the zone database has, and its form's ID fits in
// Discord's 100 characters, so a typo in the list can't reach a user.
func TestPresetZones(t *testing.T) {
	for _, z := range presetZones {
		s, err := reminder.ParseSchedule("09:00", z.name)
		if err != nil {
			t.Errorf("%q: %v", z.name, err)
			continue
		}
		if s.Timezone() != z.name {
			t.Errorf("%q parses as %q", z.name, s.Timezone())
		}
		if id := reminderTimeID + z.name; len(id) > 100 {
			t.Errorf("%q is %d characters, over 100", id, len(id))
		}
	}
}

// The "Remind me daily" button shows the menu to whoever clicks it.
func TestReminderStart(t *testing.T) {
	h := newHarness(t, Deps{})
	s := h.click("reminder/start", otherID, "tok")
	s.wantCalls(t, "callback 4")
	if want := TimezonePicker(); !reflect.DeepEqual(s.callbacks[0], *want) {
		t.Errorf("reply = %+v, want the time zone menu", s.callbacks[0])
	}
	b := RemindMeButton()[0].(discord.ActionRowRequest).Components[0].(discord.ButtonRequest)
	if b.CustomID != "reminder/start" || b.Label != "Remind me daily" || b.Emoji == nil || b.Emoji.Name != "⏰" || b.Style != discord.ButtonSecondary {
		t.Errorf("button = %+v", b)
	}
}

// A listed zone opens the form for the time, with the zone in its ID; "Other"
// opens the form that asks for the zone too.
func TestChooseZone(t *testing.T) {
	h := newHarness(t, Deps{})

	form := h.choose("reminder/tz", "America/New_York", ownerID).modal(t)
	if form.CustomID != "reminder/time/America/New_York" || form.Title != "Daily Reminder" {
		t.Errorf("form %q titled %q", form.CustomID, form.Title)
	}
	wantFields(t, form, "time")

	form = h.choose("reminder/tz", "__other__", ownerID).modal(t)
	if form.CustomID != "reminder/custom" || form.Title != "Daily Reminder" {
		t.Errorf("form %q titled %q", form.CustomID, form.Title)
	}
	wantFields(t, form, "time", "timezone")
}

// A value the menu doesn't list is an error, which the router answers.
func TestChooseZoneUnlisted(t *testing.T) {
	h := newHarness(t, Deps{})
	h.choose("reminder/tz", "Mars/Olympus", ownerID).ephemeral(t, embed.CommandFailed)
}

// wantFields checks that the form's fields are text inputs inside Labels,
// with these custom IDs in order.
func wantFields(t *testing.T, form discord.ModalRequest, ids ...string) {
	t.Helper()
	if len(form.Components) != len(ids) {
		t.Fatalf("%d fields, want %d", len(form.Components), len(ids))
	}
	for i, c := range form.Components {
		label, ok := c.(discord.LabelRequest)
		if !ok {
			t.Fatalf("field %d is %T, want a Label", i, c)
		}
		input, ok := label.Component.(discord.TextInputRequest)
		if !ok || input.CustomID != ids[i] || !input.Required {
			t.Errorf("field %d = %+v, want the required text input %q", i, label.Component, ids[i])
		}
	}
}

// The form goes to Discord as a type 9 whose data is the form, with each text
// input inside a Label (type 18), as Discord now asks.
func TestReminderFormJSON(t *testing.T) {
	tests := []struct {
		name string
		form *discord.InteractionCallbackRequest
		want string
	}{
		{"listed zone", reminderForm(reminderTimeID+"Europe/London", timeField()),
			`{"type":9,"data":{"custom_id":"reminder/time/Europe/London","title":"Daily Reminder","components":[` +
				`{"type":18,"label":"Time (24h, HH:MM)","component":{"type":4,"custom_id":"time","style":1,"placeholder":"09:00","min_length":4,"max_length":5,"required":true}}]}}`},
		{"other", reminderForm(reminderCustomID, timeField(), zoneField()),
			`{"type":9,"data":{"custom_id":"reminder/custom","title":"Daily Reminder","components":[` +
				`{"type":18,"label":"Time (24h, HH:MM)","component":{"type":4,"custom_id":"time","style":1,"placeholder":"09:00","min_length":4,"max_length":5,"required":true}},` +
				`{"type":18,"label":"IANA Timezone","component":{"type":4,"custom_id":"timezone","style":1,"placeholder":"America/New_York","max_length":64,"required":true}}]}}`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := json.Marshal(*tt.form)
			if err != nil {
				t.Fatal(err)
			}
			if string(got) != tt.want {
				t.Errorf("JSON =\n%s\nwant\n%s", got, tt.want)
			}
		})
	}
}

// A submitted form sets the reminder for the user who sent it, and the reply,
// seen only by them, says how it went.
func TestSaveReminder(t *testing.T) {
	user := func(time, zone string) usecase.SetReminderInput {
		return usecase.SetReminderInput{DiscordID: ownerID, Username: ownerName, Time: time, Timezone: zone}
	}
	tests := []struct {
		name      string
		form      string
		inputs    map[string]string
		err       error // what the use case fails with, if anything
		wantIn    usecase.SetReminderInput
		wantReply string
	}{
		{
			name: "listed zone", form: "reminder/time/Europe/London",
			inputs:    map[string]string{"time": "09:00"},
			wantIn:    user("09:00", "Europe/London"),
			wantReply: "Reminder set for **09:00** in **Europe/London**. I'll DM you each day — make sure your DMs are open.",
		},
		{
			name: "zone typed by hand", form: "reminder/custom",
			inputs:    map[string]string{"time": " 21:30 ", "timezone": " America/Argentina/Buenos_Aires "},
			wantIn:    user(" 21:30 ", " America/Argentina/Buenos_Aires "),
			wantReply: "Reminder set for **21:30** in **America/Argentina/Buenos_Aires**. I'll DM you each day — make sure your DMs are open.",
		},
		{
			name: "bad time", form: "reminder/time/Europe/London",
			inputs:    map[string]string{"time": "9:00"},
			wantIn:    user("9:00", "Europe/London"),
			wantReply: "Invalid time. Use 24-hour `HH:MM` (e.g. `09:00`).",
		},
		{
			name: "bad zone, shown trimmed", form: "reminder/custom",
			inputs:    map[string]string{"time": "09:00", "timezone": " Mars/Olympus "},
			wantIn:    user("09:00", " Mars/Olympus "),
			wantReply: "Unknown IANA timezone `Mars/Olympus`. Try `America/New_York`, `Europe/London`, `Asia/Tokyo`, etc.",
		},
		{
			name: "save fails", form: "reminder/time/Europe/London",
			inputs:    map[string]string{"time": "09:00"},
			err:       errors.New("postgres: upsert daily reminder: connection reset"),
			wantIn:    user("09:00", "Europe/London"),
			wantReply: "Couldn't save your reminder. Please try again later.",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			set := &fakeSetReminder{err: tt.err}
			h := newHarness(t, Deps{SetReminder: set})

			h.submit(tt.form, tt.inputs, ownerID).ephemeral(t, tt.wantReply)
			if len(set.got) != 1 || set.got[0] != tt.wantIn {
				t.Errorf("SetReminder got %+v, want one call with %+v", set.got, tt.wantIn)
			}
		})
	}
}
