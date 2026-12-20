package gateway

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
)

// maxPayloadSize is the largest payload Discord accepts from a client.
// Anything bigger closes the connection with 4002.
const maxPayloadSize = 4096

// decodeOpts keeps a single malformed corner of a Discord payload from
// discarding the whole event.
var decodeOpts = json.JoinOptions(
	jsontext.AllowDuplicateNames(true),
	jsontext.AllowInvalidUTF8(true),
)

// payloadResponse is every message received from the gateway.
type payloadResponse struct {
	Op Opcode         `json:"op"`
	D  jsontext.Value `json:"d"`
	S  *int64         `json:"s"`
	T  string         `json:"t"`
}

// payloadRequest is every message sent to the gateway.
type payloadRequest struct {
	Op Opcode `json:"op"`
	D  any    `json:"d"`
}

type helloResponse struct {
	HeartbeatInterval int64 `json:"heartbeat_interval"` // milliseconds
}

type readyResponse struct {
	SessionID        string          `json:"session_id"`
	ResumeGatewayURL string          `json:"resume_gateway_url"`
	Guilds           []guildResponse `json:"guilds"`
	User             struct {
		ID int64 `json:"id,string"`
	} `json:"user"` // the bot's own user
}

// guildResponse is the part of a guild object the gateway needs for its guild
// count. GUILD_CREATE sends the full object; the rest is ignored.
type guildResponse struct {
	ID          int64 `json:"id,string"`
	Unavailable bool  `json:"unavailable"`
}

type identifyRequest struct {
	Token      string                    `json:"token"`
	Intents    Intents                   `json:"intents"`
	Properties identifyPropertiesRequest `json:"properties"`
	Shard      [2]int                    `json:"shard"`
	Presence   *PresenceRequest          `json:"presence,omitzero"`
}

type identifyPropertiesRequest struct {
	OS      string `json:"os"`
	Browser string `json:"browser"`
	Device  string `json:"device"`
}

type resumeRequest struct {
	Token     string `json:"token"`
	SessionID string `json:"session_id"`
	Seq       int64  `json:"seq"`
}

// Status is the bot's online status.
type Status string

// Statuses accepted in a presence update.
const (
	StatusOnline    Status = "online"
	StatusIdle      Status = "idle"
	StatusDND       Status = "dnd"
	StatusInvisible Status = "invisible"
)

// ActivityType is the verb shown before an activity name.
type ActivityType int

// Activity types a bot may set.
const (
	ActivityPlaying   ActivityType = 0
	ActivityStreaming ActivityType = 1
	ActivityListening ActivityType = 2
	ActivityWatching  ActivityType = 3
	ActivityCustom    ActivityType = 4
	ActivityCompeting ActivityType = 5
)

// ActivityRequest is one entry in a presence's activity list.
type ActivityRequest struct {
	Name  string       `json:"name"`
	Type  ActivityType `json:"type"`
	State string       `json:"state,omitempty"`
	URL   string       `json:"url,omitempty"`
}

// PresenceRequest is sent in Identify and as op 3 Presence Update. Discord
// requires every field, so none are omitted: a nil Since is sent as null.
type PresenceRequest struct {
	Since      *int64            `json:"since"` // Unix ms when the bot went idle
	Activities []ActivityRequest `json:"activities"`
	Status     Status            `json:"status"`
	AFK        bool              `json:"afk"`
}

// Event is one dispatch (op 0) delivered to the Handler.
type Event struct {
	Shard int
	Seq   int64
	Type  string         // "INTERACTION_CREATE", "GUILD_CREATE", …
	Data  jsontext.Value // the payload's "d", undecoded
	// Joined is true on a GUILD_CREATE for a guild the shard didn't know: the
	// bot was just added to it. The GUILD_CREATEs that fill in the guilds READY
	// listed, or bring back one that was in an outage, aren't joins.
	Joined bool
}
