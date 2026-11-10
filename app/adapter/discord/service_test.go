package discord

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"cubecrafter/app/adapter/discord/gateway"
)

func TestServiceGatewayBot(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{
			"url": "wss://gateway.discord.gg",
			"shards": 9,
			"session_start_limit": {"total": 1000, "remaining": 999, "reset_after": 14400000, "max_concurrency": 1}
		}`))
	}))
	defer srv.Close()

	got, err := NewService(testClient(t, srv, "secret")).GatewayBot(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	want := gateway.BotInfo{
		URL:    "wss://gateway.discord.gg",
		Shards: 9,
		SessionStartLimit: gateway.SessionStartLimit{
			Total:          1000,
			Remaining:      999,
			ResetAfter:     4 * time.Hour,
			MaxConcurrency: 1,
		},
	}
	if got != want {
		t.Fatalf("GatewayBot = %+v, want %+v", got, want)
	}
}

func TestServiceGatewayBotErrorStatus(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, `{"message": "401: Unauthorized", "code": 0}`, http.StatusUnauthorized)
	}))
	defer srv.Close()

	_, err := NewService(testClient(t, srv, "bad")).GatewayBot(t.Context())
	if err == nil || !strings.Contains(err.Error(), "401") || !strings.Contains(err.Error(), "/gateway/bot") {
		t.Fatalf("GatewayBot = %v, want a 401 error naming /gateway/bot", err)
	}
}
