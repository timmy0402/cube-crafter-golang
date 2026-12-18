package command

import (
	"errors"
	"reflect"
	"slices"
	"testing"

	"cubecrafter/app/adapter/discord"
	"cubecrafter/app/domain/reminder"
	"cubecrafter/app/endpoints/component"
)

// /reminder has three subcommands, in this order, and a route for each.
func TestReminderDefinition(t *testing.T) {
	c := find(t, Deps{}, "reminder")
	var names []string
	for _, o := range c.Definition.Options {
		if o.Type != discord.OptionSubCommand {
			t.Errorf("option %q has type %d, want a subcommand", o.Name, o.Type)
		}
		names = append(names, o.Name)
	}
	if want := []string{"set", "disable", "show"}; !slices.Equal(names, want) {
		t.Errorf("subcommands = %q, want %q", names, want)
	}
	var keys []string
	for key := range c.Routes() {
		keys = append(keys, key)
	}
	if want := []string{"reminder disable", "reminder set", "reminder show"}; !slices.Equal(keys, want) {
		t.Errorf("routes = %q, want %q", keys, want)
	}
}

// runSub calls the handler of /reminder's subcommand sub, and checks that the
// reply is a channel message.
func runSub(t *testing.T, c Command, sub string) (*discord.InteractionCallbackRequest, error) {
	t.Helper()
	reply, err := c.Subcommands[sub](t.Context(), commandIn("reminder"))
	if reply == nil || reply.Type != discord.CallbackChannelMessage || reply.Data == nil {
		t.Fatalf("reply = %+v, want a channel message", reply)
	}
	return reply, err
}

// /reminder set answers with the time zone menu.
func TestReminderSet(t *testing.T) {
	reply, err := runSub(t, find(t, Deps{}, "reminder"), "set")
	if err != nil {
		t.Fatal(err)
	}
	if want := component.TimezonePicker(); !reflect.DeepEqual(reply, want) {
		t.Errorf("reply = %+v, want the time zone menu", reply)
	}
}

func TestReminderShow(t *testing.T) {
	london, err := reminder.ParseSchedule("09:00", "Europe/London")
	if err != nil {
		t.Fatal(err)
	}
	broken := errors.New("postgres: get daily reminder: connection reset")
	tests := []struct {
		name    string
		fake    fakeShowReminder
		want    string
		wantErr error
	}{
		{"none", fakeShowReminder{}, "No reminder set. Use `/reminder set` to create one.", nil},
		{"on", fakeShowReminder{r: reminder.Reminder{Schedule: london, Active: true}, ok: true},
			"**Daily reminder**\nTime: `09:00`\nTimezone: `Europe/London`\nStatus: **On**", nil},
		{"off", fakeShowReminder{r: reminder.Reminder{Schedule: london}, ok: true},
			"**Daily reminder**\nTime: `09:00`\nTimezone: `Europe/London`\nStatus: **Off**", nil},
		{"fails", fakeShowReminder{err: broken}, "Couldn't fetch your reminder. Please try again later.", broken},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			show := &tt.fake
			reply, err := runSub(t, find(t, Deps{ShowReminder: show}, "reminder"), "show")
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("err = %v, want %v", err, tt.wantErr)
			}
			wantText(t, reply.Data, tt.want, true)
			if show.gotID != testUserID {
				t.Errorf("asked for user %d, want %d", show.gotID, testUserID)
			}
		})
	}
}

func TestReminderDisable(t *testing.T) {
	broken := errors.New("postgres: disable daily reminder: connection reset")
	tests := []struct {
		name    string
		fake    fakeDisableReminder
		want    string
		wantErr error
	}{
		{"none", fakeDisableReminder{}, "You don't have a reminder set yet. Use `/reminder set` to create one.", nil},
		{"turned off", fakeDisableReminder{found: true}, "Your daily reminder is now off. Use `/reminder set` to turn it back on.", nil},
		{"fails", fakeDisableReminder{err: broken}, "Couldn't disable your reminder. Please try again later.", broken},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			disable := &tt.fake
			reply, err := runSub(t, find(t, Deps{DisableReminder: disable}, "reminder"), "disable")
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("err = %v, want %v", err, tt.wantErr)
			}
			wantText(t, reply.Data, tt.want, true)
			if disable.gotID != testUserID {
				t.Errorf("asked for user %d, want %d", disable.gotID, testUserID)
			}
		})
	}
}
