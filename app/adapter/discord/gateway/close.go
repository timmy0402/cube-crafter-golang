package gateway

import (
	"errors"
	"fmt"

	"github.com/coder/websocket"
)

// Discord gateway close codes.
const (
	closeUnknownError         websocket.StatusCode = 4000
	closeUnknownOpcode        websocket.StatusCode = 4001
	closeDecodeError          websocket.StatusCode = 4002
	closeNotAuthenticated     websocket.StatusCode = 4003
	closeAuthenticationFailed websocket.StatusCode = 4004
	closeAlreadyAuthenticated websocket.StatusCode = 4005
	closeInvalidSeq           websocket.StatusCode = 4007
	closeRateLimited          websocket.StatusCode = 4008
	closeSessionTimedOut      websocket.StatusCode = 4009
	closeInvalidShard         websocket.StatusCode = 4010
	closeShardingRequired     websocket.StatusCode = 4011
	closeInvalidAPIVersion    websocket.StatusCode = 4012
	closeInvalidIntents       websocket.StatusCode = 4013
	closeDisallowedIntents    websocket.StatusCode = 4014
)

var closeNames = map[websocket.StatusCode]string{
	closeUnknownError:         "unknown error",
	closeUnknownOpcode:        "unknown opcode",
	closeDecodeError:          "decode error",
	closeNotAuthenticated:     "not authenticated",
	closeAuthenticationFailed: "authentication failed",
	closeAlreadyAuthenticated: "already authenticated",
	closeInvalidSeq:           "invalid seq",
	closeRateLimited:          "rate limited",
	closeSessionTimedOut:      "session timed out",
	closeInvalidShard:         "invalid shard",
	closeShardingRequired:     "sharding required",
	closeInvalidAPIVersion:    "invalid API version",
	closeInvalidIntents:       "invalid intents",
	closeDisallowedIntents:    "disallowed intents",
}

// action is what a shard does after its connection ends.
type action int

const (
	actResume     action = iota // reconnect and Resume the session
	actReidentify               // drop the session and Identify again
	actFatal                    // stop: retrying cannot succeed
)

func (a action) String() string {
	switch a {
	case actResume:
		return "resume"
	case actReidentify:
		return "reidentify"
	case actFatal:
		return "fatal"
	default:
		return fmt.Sprintf("action(%d)", int(a))
	}
}

// classifyClose maps a close code sent by Discord to the next action.
// 4007 and 4009 mean the session is gone. Every other code that allows a
// reconnect is resumed. That includes 1000 and 1001: the docs only say these
// end the session when the client sends them. If Discord has ended the
// session anyway, it answers the Resume with op 9 and the shard identifies
// again.
func classifyClose(code websocket.StatusCode) action {
	switch code {
	case closeAuthenticationFailed,
		closeInvalidShard,
		closeShardingRequired,
		closeInvalidAPIVersion,
		closeInvalidIntents,
		closeDisallowedIntents:
		return actFatal
	case closeInvalidSeq, closeSessionTimedOut:
		return actReidentify
	default:
		return actResume
	}
}

// Reasons a connection ends that the client decided itself.
var (
	errReconnect               = errors.New("gateway: discord requested a reconnect (op 7)")
	errZombie                  = errors.New("gateway: no heartbeat ACK since the last heartbeat")
	errInvalidSession          = errors.New("gateway: invalid session, not resumable (op 9)")
	errInvalidSessionResumable = errors.New("gateway: invalid session, resumable (op 9)")
	errShutdown                = errors.New("gateway: shutting down")
	errIdentifyBudget          = errors.New("gateway: another shard used the last identify of the daily limit")
)

// classify maps the error that ended a connection to the next action.
// An error without a close code is a network failure, which the docs say to
// resume from.
func classify(err error) action {
	switch {
	case errors.Is(err, errInvalidSession):
		return actReidentify
	case errors.Is(err, errReconnect),
		errors.Is(err, errZombie),
		errors.Is(err, errInvalidSessionResumable):
		return actResume
	}
	if code := websocket.CloseStatus(err); code != -1 {
		return classifyClose(code)
	}
	return actResume
}

// CloseError is returned by Manager.Run when Discord closes a connection with
// a code that retrying cannot fix: 4004 (bad token) or 4010–4014 (bad shard,
// sharding required, bad API version, invalid or disallowed intents).
type CloseError struct {
	Shard  int
	Code   int
	Reason string
}

func (e *CloseError) Error() string {
	name := closeNames[websocket.StatusCode(e.Code)]
	return fmt.Sprintf("gateway: shard %d closed with %d (%s): %s", e.Shard, e.Code, name, e.Reason)
}

func newCloseError(shard int, err error) *CloseError {
	ce, _ := errors.AsType[websocket.CloseError](err)
	return &CloseError{Shard: shard, Code: int(ce.Code), Reason: ce.Reason}
}
