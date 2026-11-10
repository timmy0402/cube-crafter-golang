// Package gateway is the bot's own Discord gateway client: one websocket per
// shard, with Hello, heartbeats, Identify, Resume and dispatch delivery.
//
// It speaks API v10 with JSON encoding and no compression. Dispatch events are
// handed to a Handler; the package knows nothing about commands or routing.
package gateway

// APIVersion is the Discord API version the bot uses, both on the gateway
// and over REST. The discord package builds its REST base URL from it.
const APIVersion = "10"

// Opcode is a gateway payload opcode.
type Opcode int

// Gateway opcodes this client sends or handles.
const (
	opDispatch       Opcode = 0
	opHeartbeat      Opcode = 1
	opIdentify       Opcode = 2
	opPresenceUpdate Opcode = 3
	opResume         Opcode = 6
	opReconnect      Opcode = 7
	opInvalidSession Opcode = 9
	opHello          Opcode = 10
	opHeartbeatACK   Opcode = 11
)

// Intents is the bitfield of event groups requested in Identify.
type Intents int

// IntentGuilds carries GUILD_CREATE, GUILD_DELETE and the other guild
// structure events. Interactions arrive without any intent.
const IntentGuilds Intents = 1 << 0
