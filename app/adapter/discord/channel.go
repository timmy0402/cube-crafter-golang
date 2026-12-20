package discord

// ChannelType is the kind of a channel.
type ChannelType int

// Channel types a message can be posted in.
const (
	ChannelGuildText         ChannelType = 0
	ChannelDM                ChannelType = 1
	ChannelGuildAnnouncement ChannelType = 5
)

// OverwriteType says whom a permission overwrite applies to.
type OverwriteType int

// Permission overwrite targets.
const (
	OverwriteRole   OverwriteType = 0
	OverwriteMember OverwriteType = 1
)

// createDMRequest is the body of POST /users/@me/channels.
type createDMRequest struct {
	RecipientID int64 `json:"recipient_id,string"`
}

// channelResponse is a channel: the DM channel POST /users/@me/channels
// returns, or one of a guild's channels in GUILD_CREATE.
type channelResponse struct {
	ID                   int64               `json:"id,string"`
	Type                 ChannelType         `json:"type"`
	Position             int                 `json:"position"`
	PermissionOverwrites []overwriteResponse `json:"permission_overwrites"`
}

// overwriteResponse is a channel's permission overwrite for one role or
// member. Discord sends the bit sets as strings.
type overwriteResponse struct {
	ID    int64         `json:"id,string"`
	Type  OverwriteType `json:"type"`
	Allow Permissions   `json:"allow,string"`
	Deny  Permissions   `json:"deny,string"`
}
