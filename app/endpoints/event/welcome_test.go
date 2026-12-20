package event

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"reflect"
	"strings"
	"testing"

	"cubecrafter/app/adapter/discord"
	"cubecrafter/app/endpoints/embed"
)

const (
	guildID = 100 // also the @everyone role's ID
	botID   = 900
	botRole = 200
)

type botUser int64

func (b botUser) UserID() int64 { return int64(b) }

// fakeSender records the messages it is asked to post, and returns err.
type fakeSender struct {
	err      error
	channels []int64
	messages []discord.MessageRequest
}

func (f *fakeSender) SendMessage(_ context.Context, channelID int64, m discord.MessageRequest) error {
	f.channels = append(f.channels, channelID)
	f.messages = append(f.messages, m)
	return f.err
}

// guild is a server where @everyone may see channels and the bot's role may
// post with embeds, holding these channels, with channel 10 as its system
// channel.
func guild(channels ...discord.Channel) discord.GuildCreate {
	return discord.GuildCreate{
		ID: guildID, Name: "Cube Club", OwnerID: 1, SystemChannelID: 10,
		Roles: []discord.Role{
			{ID: guildID, Permissions: discord.PermissionViewChannel},
			{ID: botRole, Permissions: discord.PermissionSendMessages | discord.PermissionEmbedLinks},
		},
		Channels: channels,
		Members:  []discord.Member{{UserID: botID, Roles: []int64{botRole}}},
	}
}

// denyBot is an overwrite that stops the bot's role from posting.
var denyBot = []discord.PermissionOverwrite{{ID: botRole, Type: discord.OverwriteRole, Deny: discord.PermissionSendMessages}}

func TestWelcomeChannel(t *testing.T) {
	text := func(id int64, position int, overwrites ...discord.PermissionOverwrite) discord.Channel {
		return discord.Channel{ID: id, Type: discord.ChannelGuildText, Position: position, Overwrites: overwrites}
	}
	tests := []struct {
		name   string
		g      discord.GuildCreate
		want   int64
		wantOK bool
	}{
		{"the system channel", guild(text(11, 0), text(10, 5)), 10, true},
		// Not the voice channel, though it comes first, nor channel 13, which
		// comes after 12 in the list.
		{"the system channel refused: the first channel the bot may post in",
			guild(text(10, 0, denyBot...), discord.Channel{ID: 14, Type: 2, Position: 0}, text(13, 2), text(12, 1)), 12, true},
		{"an announcement channel counts", guild(text(10, 0, denyBot...), discord.Channel{ID: 15, Type: discord.ChannelGuildAnnouncement, Position: 1}), 15, true},
		{"no system channel", func() discord.GuildCreate { g := guild(text(11, 0)); g.SystemChannelID = 0; return g }(), 11, true},
		{"nowhere to post", guild(text(10, 0, denyBot...), text(11, 1, denyBot...)), 0, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, ok := welcomeChannel(tt.g, botID)
			if got != tt.want || ok != tt.wantOK {
				t.Fatalf("welcomeChannel = %d, %v; want %d, %v", got, ok, tt.want, tt.wantOK)
			}
		})
	}
}

func TestWelcome(t *testing.T) {
	general := discord.Channel{ID: 10, Type: discord.ChannelGuildText}
	tests := []struct {
		name         string
		g            discord.GuildCreate
		sendErr      error
		wantChannels []int64
		wantLog      string
	}{
		{"sent", guild(general), nil, []int64{10}, "event: welcome sent"},
		{"refused by Discord", guild(general), &discord.APIError{Route: "POST /channels/{channel}/messages", Status: 403, Code: 50013}, []int64{10}, "level=INFO msg=\"event: welcome refused\""},
		{"failed", guild(general), errors.New("connection reset"), []int64{10}, "level=WARN msg=\"event: welcome failed\""},
		{"nowhere to post", guild(discord.Channel{ID: 10, Type: discord.ChannelGuildText, Overwrites: denyBot}), nil, nil, "event: no channel to post the welcome in"},
		{"the bot's member missing", func() discord.GuildCreate { g := guild(general); g.Members = nil; return g }(), nil, nil, "level=WARN"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var logs bytes.Buffer
			sender := &fakeSender{err: tt.sendErr}
			Welcome(sender, botUser(botID), slog.New(slog.NewTextHandler(&logs, nil)))(t.Context(), tt.g)

			if !reflect.DeepEqual(sender.channels, tt.wantChannels) {
				t.Fatalf("posted in %v, want %v", sender.channels, tt.wantChannels)
			}
			for _, m := range sender.messages {
				if !reflect.DeepEqual(m, discord.MessageRequest{Embeds: []discord.EmbedRequest{embed.Welcome()}}) {
					t.Fatalf("posted %+v, want the welcome embed", m)
				}
			}
			if !strings.Contains(logs.String(), tt.wantLog) {
				t.Fatalf("log:\n%s\nwant it to contain %q", logs.String(), tt.wantLog)
			}
		})
	}
}
