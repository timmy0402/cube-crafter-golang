package discord

import (
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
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

// GuildMemberIDs asks for 1,000 members a page, each page after the highest
// user ID of the one before, and stops at the first short page.
func TestServiceGuildMemberIDs(t *testing.T) {
	tests := []struct {
		name      string
		members   int
		wantAfter []int // index of the member each request starts after, -1 for the start
	}{
		{"empty guild", 0, []int{-1}},
		{"one short page", 3, []int{-1}},
		{"exactly one page", 1000, []int{-1, 999}},
		{"three pages", 2500, []int{-1, 999, 1999}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ids := make([]int64, tt.members)
			for i := range ids {
				ids[i] = 80351110224678912 + int64(i)*7 // snowflake-sized, not contiguous
			}
			srv, queries := memberServer(t, ids)

			got, err := NewService(testClient(t, srv, "t")).GuildMemberIDs(t.Context(), testGuildID)
			if err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(got, ids) {
				t.Errorf("GuildMemberIDs returned %d IDs, want all %d in order", len(got), len(ids))
			}
			qs := queries()
			if len(qs) != len(tt.wantAfter) {
				t.Fatalf("made %d requests, want %d", len(qs), len(tt.wantAfter))
			}
			for i, q := range qs {
				want := "0"
				if tt.wantAfter[i] >= 0 {
					want = strconv.FormatInt(ids[tt.wantAfter[i]], 10)
				}
				if q.Get("limit") != "1000" || q.Get("after") != want {
					t.Errorf("request %d: limit=%s after=%s, want limit=1000 after=%s", i, q.Get("limit"), q.Get("after"), want)
				}
			}
		})
	}
}

// Discord marks a member's user optional; a member without one is skipped.
func TestServiceGuildMemberIDsSkipsMemberWithoutUser(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`[{"user": {"id": "5", "username": "a"}}, {"nick": "no user"}, {"user": {"id": "9", "username": "b"}}]`))
	}))
	defer srv.Close()

	got, err := NewService(testClient(t, srv, "t")).GuildMemberIDs(t.Context(), testGuildID)
	if err != nil || !slices.Equal(got, []int64{5, 9}) {
		t.Fatalf("GuildMemberIDs = %v, %v; want [5 9]", got, err)
	}
}

// A full page whose highest user ID doesn't move past after would be asked for
// again forever, so it is an error instead.
func TestServiceGuildMemberIDsStuckPage(t *testing.T) {
	var requests atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		requests.Add(1)
		_, _ = w.Write([]byte("[" + strings.Repeat(`{"nick": "x"},`, 999) + `{"nick": "x"}]`))
	}))
	defer srv.Close()

	_, err := NewService(testClient(t, srv, "t")).GuildMemberIDs(t.Context(), testGuildID)
	if err == nil || !strings.Contains(err.Error(), "no higher user ID") {
		t.Fatalf("GuildMemberIDs = %v, want an error about the page not moving", err)
	}
	if n := requests.Load(); n != 1 {
		t.Errorf("made %d requests, want 1", n)
	}
}

// An error status, such as Discord refusing the call without the Server
// Members intent, names the route. The 403 here is a fake answer.
func TestServiceGuildMemberIDsErrorStatus(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, `{"message": "Missing Access", "code": 50001}`, http.StatusForbidden)
	}))
	defer srv.Close()

	_, err := NewService(testClient(t, srv, "t")).GuildMemberIDs(t.Context(), testGuildID)
	if err == nil || !strings.Contains(err.Error(), "403") || !strings.Contains(err.Error(), "GET /guilds/{guild}/members") {
		t.Fatalf("GuildMemberIDs = %v, want a 403 error naming the route", err)
	}
}

func TestServiceGuildName(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/api/v10/guilds/300" {
			t.Errorf("request = %s %s, want GET /api/v10/guilds/300", r.Method, r.URL.Path)
		}
		_, _ = w.Write([]byte(`{"id": "300", "name": "Cube Club", "roles": [], "emojis": []}`))
	}))
	defer srv.Close()

	got, err := NewService(testClient(t, srv, "t")).GuildName(t.Context(), testGuildID)
	if err != nil || got != "Cube Club" {
		t.Fatalf("GuildName = %q, %v; want Cube Club", got, err)
	}
}

func TestServiceGuildNameErrorStatus(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, `{"message": "Unknown Guild", "code": 10004}`, http.StatusNotFound)
	}))
	defer srv.Close()

	_, err := NewService(testClient(t, srv, "t")).GuildName(t.Context(), testGuildID)
	if err == nil || !strings.Contains(err.Error(), "404") || !strings.Contains(err.Error(), "GET /guilds/{guild}") {
		t.Fatalf("GuildName = %v, want a 404 error naming the route", err)
	}
}

func TestServiceSendFollowup(t *testing.T) {
	srv, last := recordingServer(t, http.StatusOK)
	if err := NewService(testClient(t, srv, "t")).SendFollowup(t.Context(), 200, "tok", MessageRequest{Content: "hi"}); err != nil {
		t.Fatalf("SendFollowup = %v, want nil", err)
	}
	if got := last(); got.method != http.MethodPost || got.path != "/api/v10/webhooks/200/tok" {
		t.Fatalf("request = %s %s, want POST to the interaction's webhook", got.method, got.path)
	}
}

func TestServiceSendFollowupErrorHidesToken(t *testing.T) {
	const token = "secret-interaction-token"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, `{"message": "Unknown Webhook", "code": 10015}`, http.StatusNotFound)
	}))
	defer srv.Close()

	err := NewService(testClient(t, srv, "t")).SendFollowup(t.Context(), 200, token, MessageRequest{Content: "hi"})
	if err == nil || !strings.Contains(err.Error(), "404") || !strings.Contains(err.Error(), "POST /webhooks/{app}/{token}") {
		t.Fatalf("SendFollowup = %v, want a 404 error naming the route", err)
	}
	if strings.Contains(err.Error(), token) {
		t.Fatalf("SendFollowup = %v, want the token left out", err)
	}
}
