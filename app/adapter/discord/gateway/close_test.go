package gateway

import (
	"errors"
	"fmt"
	"testing"

	"github.com/coder/websocket"
)

func TestClassifyClose(t *testing.T) {
	tests := []struct {
		code websocket.StatusCode
		want action
	}{
		{4000, actResume},
		{4001, actResume},
		{4002, actResume},
		{4003, actResume},
		{4005, actResume},
		{4008, actResume},
		{websocket.StatusAbnormalClosure, actResume},
		{websocket.StatusNormalClosure, actResume},
		{websocket.StatusGoingAway, actResume},
		{4007, actReidentify},
		{4009, actReidentify},
		{4004, actFatal},
		{4010, actFatal},
		{4011, actFatal},
		{4012, actFatal},
		{4013, actFatal},
		{4014, actFatal},
	}
	for _, tt := range tests {
		if got := classifyClose(tt.code); got != tt.want {
			t.Errorf("classifyClose(%d) = %v, want %v", tt.code, got, tt.want)
		}
	}
}

func TestClassify(t *testing.T) {
	tests := []struct {
		name string
		err  error
		want action
	}{
		{"op 7 reconnect", errReconnect, actResume},
		{"zombie", errZombie, actResume},
		{"invalid session, resumable", errInvalidSessionResumable, actResume},
		{"invalid session", errInvalidSession, actReidentify},
		{"network error", errors.New("connection reset by peer"), actResume},
		{"dial error", &dialError{errors.New("no such host")}, actResume},
		{"wrapped fatal close", fmt.Errorf("read: %w", websocket.CloseError{Code: 4004}), actFatal},
		{"wrapped session timeout", fmt.Errorf("read: %w", websocket.CloseError{Code: 4009}), actReidentify},
	}
	for _, tt := range tests {
		if got := classify(tt.err); got != tt.want {
			t.Errorf("%s: classify = %v, want %v", tt.name, got, tt.want)
		}
	}
}

func TestNewCloseError(t *testing.T) {
	err := fmt.Errorf("read: %w", websocket.CloseError{Code: 4004, Reason: "Authentication failed."})
	ce := newCloseError(2, err)
	if ce.Shard != 2 || ce.Code != 4004 || ce.Reason != "Authentication failed." {
		t.Fatalf("newCloseError = %+v", ce)
	}
	want := "gateway: shard 2 closed with 4004 (authentication failed): Authentication failed."
	if got := ce.Error(); got != want {
		t.Fatalf("Error() = %q, want %q", got, want)
	}
}
