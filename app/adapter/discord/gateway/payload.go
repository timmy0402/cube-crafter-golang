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

// payload is every message received from the gateway.
type payload struct {
	Op Opcode         `json:"op"`
	D  jsontext.Value `json:"d"`
	S  *int64         `json:"s"`
	T  string         `json:"t"`
}

// outbound is every message sent to the gateway.
type outbound struct {
	Op Opcode `json:"op"`
	D  any    `json:"d"`
}

type helloData struct {
	HeartbeatInterval int64 `json:"heartbeat_interval"` // milliseconds
}

type readyData struct {
	SessionID        string     `json:"session_id"`
	ResumeGatewayURL string     `json:"resume_gateway_url"`
	Guilds           []guildRef `json:"guilds"`
}

// guildRef is the part of a guild object the gateway needs for its guild
// count. GUILD_CREATE sends the full object; the rest is ignored.
type guildRef struct {
	ID          int64 `json:"id,string"`
	Unavailable bool  `json:"unavailable"`
}

type identifyData struct {
	Token      string             `json:"token"`
	Intents    Intents            `json:"intents"`
	Properties identifyProperties `json:"properties"`
	Shard      [2]int             `json:"shard"`
	Presence   *Presence          `json:"presence,omitzero"`
}

type identifyProperties struct {
	OS      string `json:"os"`
	Browser string `json:"browser"`
	Device  string `json:"device"`
}

type resumeData struct {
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

// Activity is one entry in a presence's activity list.
type Activity struct {
	Name  string       `json:"name"`
	Type  ActivityType `json:"type"`
	State string       `json:"state,omitempty"`
	URL   string       `json:"url,omitempty"`
}

// Presence is sent in Identify and as op 3 Presence Update. Discord requires
// every field, so none are omitted: a nil Since is sent as null.
type Presence struct {
	Since      *int64     `json:"since"` // Unix ms when the bot went idle
	Activities []Activity `json:"activities"`
	Status     Status     `json:"status"`
	AFK        bool       `json:"afk"`
}

// Event is one dispatch (op 0) delivered to the Handler.
type Event struct {
	Shard int
	Seq   int64
	Type  string         // "INTERACTION_CREATE", "GUILD_CREATE", …
	Data  jsontext.Value // the payload's "d", undecoded
}
