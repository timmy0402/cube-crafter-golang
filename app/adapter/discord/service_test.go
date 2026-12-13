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

func TestServiceRespondInteraction(t *testing.T) {
	srv, last := recordingServer(t, http.StatusNoContent)
	reply := InteractionCallbackRequest{Type: CallbackChannelMessage, Data: &MessageRequest{Content: "hi"}}

	if err := NewService(testClient(t, srv, "t")).RespondInteraction(t.Context(), 5, "tok", reply); err != nil {
		t.Fatalf("RespondInteraction = %v, want nil", err)
	}
	if got := last(); got.path != "/api/v10/interactions/5/tok/callback" {
		t.Fatalf("path = %q, want the callback of interaction 5", got.path)
	}
}

func TestServiceRespondInteractionErrorHidesToken(t *testing.T) {
	const token = "secret-interaction-token"
	t.Run("error status", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			http.Error(w, `{"message": "Invalid Form Body", "code": 50035}`, http.StatusBadRequest)
		}))
		defer srv.Close()

		err := NewService(testClient(t, srv, "t")).RespondInteraction(t.Context(), 5, token, InteractionCallbackRequest{Type: CallbackChannelMessage})
		if err == nil || !strings.Contains(err.Error(), "400") || !strings.Contains(err.Error(), "Invalid Form Body") {
			t.Fatalf("RespondInteraction = %v, want a 400 error with Discord's message", err)
		}
		if strings.Contains(err.Error(), token) {
			t.Fatalf("RespondInteraction = %v, want the token left out", err)
		}
	})
	t.Run("transport error", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
		c := testClient(t, srv, "t")
		srv.Close() // every request now fails to connect

		err := NewService(c).RespondInteraction(t.Context(), 5, token, InteractionCallbackRequest{Type: CallbackChannelMessage})
		if err == nil {
			t.Fatal("RespondInteraction = nil, want a connection error")
		}
		if strings.Contains(err.Error(), token) {
			t.Fatalf("RespondInteraction = %v, want the token left out", err)
		}
	})
}

func TestServiceRegisterCommands(t *testing.T) {
	cmds := []ApplicationCommandRequest{{Name: "help", Description: "d", Type: CommandChatInput}}
	tests := []struct {
		name     string
		guildID  int64
		wantPath string
	}{
		{"global when guild is 0", 0, "/api/v10/applications/1/commands"},
		{"guild", 2, "/api/v10/applications/1/guilds/2/commands"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			srv, last := recordingServer(t, http.StatusOK)
			if err := NewService(testClient(t, srv, "t")).RegisterCommands(t.Context(), 1, tt.guildID, cmds); err != nil {
				t.Fatalf("RegisterCommands = %v, want nil", err)
			}
			if got := last(); got.method != http.MethodPut || got.path != tt.wantPath {
				t.Fatalf("request = %s %s, want PUT %s", got.method, got.path, tt.wantPath)
			}
		})
	}
}

func TestServiceRegisterCommandsErrorStatus(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, `{"message": "Invalid Form Body", "code": 50035}`, http.StatusBadRequest)
	}))
	defer srv.Close()

	err := NewService(testClient(t, srv, "t")).RegisterCommands(t.Context(), 1, 2, nil)
	if err == nil || !strings.Contains(err.Error(), "400") || !strings.Contains(err.Error(), "/guilds/{guild}/commands") {
		t.Fatalf("RegisterCommands = %v, want a 400 error naming the guild route", err)
	}
}

func TestServiceEditOriginalResponse(t *testing.T) {
	srv, last := recordingServer(t, http.StatusOK)
	if err := NewService(testClient(t, srv, "t")).EditOriginalResponse(t.Context(), 200, "tok", MessageRequest{Content: "hi"}); err != nil {
		t.Fatalf("EditOriginalResponse = %v, want nil", err)
	}
	if got := last(); got.method != http.MethodPatch || got.path != "/api/v10/webhooks/200/tok/messages/@original" {
		t.Fatalf("request = %s %s, want PATCH of @original", got.method, got.path)
	}
}

func TestServiceEditOriginalResponseErrorHidesToken(t *testing.T) {
	const token = "secret-interaction-token"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, `{"message": "Unknown Webhook", "code": 10015}`, http.StatusNotFound)
	}))
	defer srv.Close()

	err := NewService(testClient(t, srv, "t")).EditOriginalResponse(t.Context(), 200, token, MessageRequest{Content: "hi"})
	if err == nil || !strings.Contains(err.Error(), "404") || !strings.Contains(err.Error(), "PATCH /webhooks/{app}/{token}/messages/@original") {
		t.Fatalf("EditOriginalResponse = %v, want a 404 error naming the route", err)
	}
	if strings.Contains(err.Error(), token) {
		t.Fatalf("EditOriginalResponse = %v, want the token left out", err)
	}
}
