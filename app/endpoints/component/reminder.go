package component

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"cubecrafter/app/adapter/discord"
	"cubecrafter/app/domain/reminder"
	"cubecrafter/app/endpoints"
	"cubecrafter/app/endpoints/embed"
	"cubecrafter/app/usecase"
)

// The custom IDs of the reminder flow: a button or /reminder set shows the time
// zone menu, and a choice there opens a form for the time. A listed zone
// travels in the form's ID, so the flow keeps no state between the menu and
// the form: the menu keeps working after a restart, and never expires.
const (
	reminderStartID  = "reminder/start"  // the "Remind me daily" button
	reminderZoneID   = "reminder/tz"     // the time zone menu
	reminderTimeID   = "reminder/time/"  // followed by a listed zone: the form for it
	reminderCustomID = "reminder/custom" // the form for a zone typed by hand

	// The custom IDs of the forms' text inputs.
	reminderTimeInput = "time"
	reminderZoneInput = "timezone"

	// otherZone is the menu's value for a zone it doesn't list.
	otherZone = "__other__"
)

// timeZone is a zone the menu lists: what it shows, and the IANA name.
type timeZone struct {
	label, name string
}

// presetZones are the zones the menu lists, in order. With "Other" after them
// they make 25 options, the most a menu can hold.
var presetZones = []timeZone{
	{"UTC", "UTC"},
	{"America/Los_Angeles (PT)", "America/Los_Angeles"},
	{"America/Denver (MT)", "America/Denver"},
	{"America/Chicago (CT)", "America/Chicago"},
	{"America/New_York (ET)", "America/New_York"},
	{"America/Toronto", "America/Toronto"},
	{"America/Mexico_City", "America/Mexico_City"},
	{"America/Sao_Paulo", "America/Sao_Paulo"},
	{"Europe/London", "Europe/London"},
	{"Europe/Paris", "Europe/Paris"},
	{"Europe/Berlin", "Europe/Berlin"},
	{"Europe/Athens", "Europe/Athens"},
	{"Europe/Moscow", "Europe/Moscow"},
	{"Africa/Cairo", "Africa/Cairo"},
	{"Africa/Johannesburg", "Africa/Johannesburg"},
	{"Asia/Dubai", "Asia/Dubai"},
	{"Asia/Kolkata (IST)", "Asia/Kolkata"},
	{"Asia/Bangkok", "Asia/Bangkok"},
	{"Asia/Singapore", "Asia/Singapore"},
	{"Asia/Shanghai", "Asia/Shanghai"},
	{"Asia/Tokyo (JST)", "Asia/Tokyo"},
	{"Asia/Seoul", "Asia/Seoul"},
	{"Australia/Sydney", "Australia/Sydney"},
	{"Pacific/Auckland", "Pacific/Auckland"},
}

// TimezonePicker is the reply that starts setting a reminder: the time zone
// menu, seen only by the user who asked. /reminder set and the "Remind me
// daily" button both answer with it.
func TimezonePicker() *discord.InteractionCallbackRequest {
	options := make([]discord.SelectOptionRequest, 0, len(presetZones)+1)
	for _, z := range presetZones {
		options = append(options, discord.SelectOptionRequest{Label: z.label, Value: z.name})
	}
	options = append(options, discord.SelectOptionRequest{
		Label:       "Other (type custom IANA)...",
		Value:       otherZone,
		Description: "Use this if your timezone isn't listed",
	})
	menu := discord.StringSelectRequest{CustomID: reminderZoneID, Options: options, Placeholder: "Pick your timezone"}
	return &discord.InteractionCallbackRequest{
		Type: discord.CallbackChannelMessage,
		Data: &discord.MessageRequest{
			Content:    embed.PickTimezone,
			Flags:      discord.MessageFlagEphemeral,
			Components: []discord.ComponentRequest{discord.ActionRowRequest{Components: []discord.ComponentRequest{menu}}},
		},
	}
}

// RemindMeButton is a row with the "Remind me daily" button, which shows the
// time zone menu to whoever clicks it.
func RemindMeButton() []discord.ComponentRequest {
	button := discord.ButtonRequest{
		Style:    discord.ButtonSecondary,
		Label:    "Remind me daily",
		Emoji:    &discord.EmojiRequest{Name: "⏰"},
		CustomID: reminderStartID,
	}
	return []discord.ComponentRequest{discord.ActionRowRequest{Components: []discord.ComponentRequest{button}}}
}

// reminderRoutes are the routes of the reminder flow: the button, the menu,
// and the two forms. None checks who clicks: the menu and the forms are seen
// only by the user who opened them, and the button opens a menu for whoever
// clicks it.
func reminderRoutes(set SetReminder) []Route {
	return []Route{
		{reminderStartID, func(context.Context, *discord.Interaction) (*discord.InteractionCallbackRequest, error) {
			return TimezonePicker(), nil
		}},
		{reminderZoneID, chooseZone},
		{reminderTimeID + "{tz...}", func(ctx context.Context, in *discord.Interaction) (*discord.InteractionCallbackRequest, error) {
			return saveReminder(ctx, set, in, endpoints.PathValue(ctx, "tz"))
		}},
		{reminderCustomID, func(ctx context.Context, in *discord.Interaction) (*discord.InteractionCallbackRequest, error) {
			return saveReminder(ctx, set, in, in.Component.Inputs[reminderZoneInput])
		}},
	}
}

// chooseZone answers a choice in the time zone menu with the form for the
// time. A listed zone goes in the form's ID; "Other" gets a form that asks
// for the zone too. A value the menu doesn't list is an error.
func chooseZone(_ context.Context, in *discord.Interaction) (*discord.InteractionCallbackRequest, error) {
	if len(in.Component.Values) != 1 {
		return nil, fmt.Errorf("component: time zone menu: %d values, want 1", len(in.Component.Values))
	}
	v := in.Component.Values[0]
	if v == otherZone {
		return reminderForm(reminderCustomID, timeField(), zoneField()), nil
	}
	if !slices.ContainsFunc(presetZones, func(z timeZone) bool { return z.name == v }) {
		return nil, fmt.Errorf("component: time zone menu: %q isn't a listed zone", v)
	}
	return reminderForm(reminderTimeID+v, timeField()), nil
}

// reminderForm is a form for the reminder, with these fields.
func reminderForm(customID string, fields ...discord.ComponentRequest) *discord.InteractionCallbackRequest {
	return &discord.InteractionCallbackRequest{
		Type:  discord.CallbackModal,
		Modal: &discord.ModalRequest{CustomID: customID, Title: "Daily Reminder", Components: fields},
	}
}

// timeField is the form's field for the time. Its length lets "9:00" through
// so that the reply can say why it's refused.
func timeField() discord.ComponentRequest {
	return discord.LabelRequest{
		Label: "Time (24h, HH:MM)",
		Component: discord.TextInputRequest{
			CustomID:    reminderTimeInput,
			Style:       discord.TextInputShort,
			Placeholder: "09:00",
			MinLength:   4,
			MaxLength:   5,
			Required:    true,
		},
	}
}

// zoneField is the form's field for a zone typed by hand.
func zoneField() discord.ComponentRequest {
	return discord.LabelRequest{
		Label: "IANA Timezone",
		Component: discord.TextInputRequest{
			CustomID:    reminderZoneInput,
			Style:       discord.TextInputShort,
			Placeholder: "America/New_York",
			MaxLength:   64,
			Required:    true,
		},
	}
}

// saveReminder sets the reminder from a submitted form, at the time typed and
// in zone tz, and says how it went. A time or zone that doesn't parse gets
// its own line; the user then picks from the menu again, since a form can't
// answer a form.
func saveReminder(ctx context.Context, set SetReminder, in *discord.Interaction, tz string) (*discord.InteractionCallbackRequest, error) {
	s, err := set.Execute(ctx, usecase.SetReminderInput{
		DiscordID: in.User.ID,
		Username:  in.User.Username,
		Time:      in.Component.Inputs[reminderTimeInput],
		Timezone:  tz,
	})
	switch {
	case errors.Is(err, reminder.ErrInvalidTime):
		return ephemeral(embed.InvalidReminderTime), nil
	case errors.Is(err, reminder.ErrInvalidTimezone):
		return ephemeral(embed.UnknownTimezone(strings.TrimSpace(tz))), nil
	case err != nil:
		return ephemeral(embed.ReminderSaveFailed), err
	}
	return ephemeral(embed.ReminderSet(s)), nil
}
