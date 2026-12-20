package discord

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"strconv"
)

// GuildCreate is a GUILD_CREATE event: a guild the bot is in, with what it
// needs to choose a channel to post in.
type GuildCreate struct {
	ID              int64
	Name            string
	OwnerID         int64
	SystemChannelID int64 // where Discord posts its own notices; 0 if none
	Roles           []Role
	Channels        []Channel
	// Members is who Discord sends with the event. Without the presences
	// intent, which the bot doesn't request, that is the bot itself and the
	// users in voice channels.
	Members []Member
}

// Role is one of a guild's roles. The @everyone role has the guild's ID.
type Role struct {
	ID          int64
	Permissions Permissions
}

// Channel is one of a guild's channels.
type Channel struct {
	ID         int64
	Type       ChannelType
	Position   int // the order Discord's app lists the channels in
	Overwrites []PermissionOverwrite
}

// PermissionOverwrite changes a role's or a member's permissions in one
// channel.
type PermissionOverwrite struct {
	ID          int64 // the role's or the member's user ID
	Type        OverwriteType
	Allow, Deny Permissions
}

// Member is a member of a guild, with the IDs of their roles.
type Member struct {
	UserID int64
	Roles  []int64
}

// guildCreateResponse is the "d" of GUILD_CREATE, with only the fields
// GuildCreate holds.
type guildCreateResponse struct {
	ID              int64                       `json:"id,string"`
	Name            string                      `json:"name"`
	OwnerID         int64                       `json:"owner_id,string"`
	SystemChannelID int64                       `json:"system_channel_id,string"`
	Roles           []roleResponse              `json:"roles"`
	Channels        []channelResponse           `json:"channels"`
	Members         []guildCreateMemberResponse `json:"members"`
}

type roleResponse struct {
	ID          int64       `json:"id,string"`
	Permissions Permissions `json:"permissions,string"`
}

type guildCreateMemberResponse struct {
	User  *userResponse `json:"user"`
	Roles []string      `json:"roles"` // role IDs, as snowflake strings
}

// DecodeGuildCreate converts the data of a GUILD_CREATE event. It fails if
// the data doesn't decode, or has no guild ID.
func DecodeGuildCreate(data jsontext.Value) (GuildCreate, error) {
	var r guildCreateResponse
	if err := json.Unmarshal(data, &r, decodeOpts); err != nil {
		return GuildCreate{}, fmt.Errorf("discord: decode guild: %w", err)
	}
	if r.ID == 0 {
		return GuildCreate{}, fmt.Errorf("discord: decode guild: no id")
	}
	g := GuildCreate{ID: r.ID, Name: r.Name, OwnerID: r.OwnerID, SystemChannelID: r.SystemChannelID}
	for _, role := range r.Roles {
		g.Roles = append(g.Roles, Role(role))
	}
	for _, c := range r.Channels {
		ch := Channel{ID: c.ID, Type: c.Type, Position: c.Position}
		for _, o := range c.PermissionOverwrites {
			ch.Overwrites = append(ch.Overwrites, PermissionOverwrite(o))
		}
		g.Channels = append(g.Channels, ch)
	}
	for _, m := range r.Members {
		if m.User == nil {
			continue
		}
		member := Member{UserID: m.User.ID}
		for _, s := range m.Roles {
			id, err := strconv.ParseInt(s, 10, 64)
			if err != nil {
				return GuildCreate{}, fmt.Errorf("discord: decode guild: member %d: role %q is not an ID", m.User.ID, s)
			}
			member.Roles = append(member.Roles, id)
		}
		g.Members = append(g.Members, member)
	}
	return g, nil
}
