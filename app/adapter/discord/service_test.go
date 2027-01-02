package discord

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"cubecrafter/app/adapter/discord/gateway"
	"cubecrafter/app/usecase"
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

// dmServer plays Discord's side of a direct message: POST /users/@me/channels
// opens channel 777, and POST /channels/777/messages answers with status and
// body. The returned func gives every request it received, in order.
func dmServer(t *testing.T, status int, body string) (*httptest.Server, func() []recordedRequest) {
	t.Helper()
	var (
		mu  sync.Mutex
		got []recordedRequest
	)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		mu.Lock()
		got = append(got, recordedRequest{r.Method, r.URL.Path, r.Header.Get("Content-Type"), string(b)})
		mu.Unlock()
		switch r.URL.Path {
		case "/api/v10/users/@me/channels":
			_, _ = w.Write([]byte(`{"id": "777", "type": 1, "recipients": []}`))
		case "/api/v10/channels/777/messages":
			w.WriteHeader(status)
			_, _ = w.Write([]byte(body))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return srv, func() []recordedRequest {
		mu.Lock()
		defer mu.Unlock()
		return slices.Clone(got)
	}
}

func TestServiceSendDM(t *testing.T) {
	srv, requests := dmServer(t, http.StatusOK, `{"id": "1"}`)
	if err := NewService(testClient(t, srv, "t")).SendDM(t.Context(), 500, MessageRequest{Content: "hello"}); err != nil {
		t.Fatalf("SendDM = %v, want nil", err)
	}
	want := []recordedRequest{
		{http.MethodPost, "/api/v10/users/@me/channels", "application/json", `{"recipient_id":"500"}`},
		{http.MethodPost, "/api/v10/channels/777/messages", "application/json", `{"content":"hello"}`},
	}
	if got := requests(); !slices.Equal(got, want) {
		t.Fatalf("requests = %+v, want %+v", got, want)
	}
}

// A refused direct message matches usecase.ErrRecipientUnreachable only when
// Discord says the user can't be messaged.
func TestServiceSendDMRefused(t *testing.T) {
	tests := []struct {
		name            string
		body            string
		wantUnreachable bool
	}{
		{"DMs closed", `{"message": "Cannot send messages to this user", "code": 50007}`, true},
		{"no mutual guilds", `{"message": "Cannot send messages to this user due to having no mutual guilds", "code": 50278}`, true},
		{"missing permissions", `{"message": "Missing Permissions", "code": 50013}`, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			srv, _ := dmServer(t, http.StatusForbidden, tt.body)
			err := NewService(testClient(t, srv, "t")).SendDM(t.Context(), 500, MessageRequest{Content: "hello"})
			if got := errors.Is(err, usecase.ErrRecipientUnreachable); got != tt.wantUnreachable {
				t.Fatalf("SendDM = %v; unreachable %v, want %v", err, got, tt.wantUnreachable)
			}
			apiErr, ok := errors.AsType[*APIError](err)
			if !ok || apiErr.Status != http.StatusForbidden || apiErr.Route != "POST /channels/{channel}/messages" {
				t.Fatalf("SendDM = %v, want an *APIError: 403 on the message route", err)
			}
		})
	}
}

// A direct message refused with a 429 whose wait won't fit in the caller's
// time comes back at once, matching usecase.ErrRateLimited: nothing was sent.
func TestServiceSendDMRateLimited(t *testing.T) {
	srv, requests := dmServer(t, http.StatusTooManyRequests, `{"message": "You are being rate limited.", "retry_after": 60, "global": false}`)
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()

	err := NewService(testClient(t, srv, "t")).SendDM(ctx, 500, MessageRequest{Content: "hello"})
	if !errors.Is(err, usecase.ErrRateLimited) || errors.Is(err, usecase.ErrRecipientUnreachable) {
		t.Fatalf("SendDM = %v, want it to match ErrRateLimited only", err)
	}
	if n := len(requests()); n != 2 {
		t.Fatalf("%d requests, want 2: the DM channel, then one message attempt", n)
	}
}

func TestServiceSendMessage(t *testing.T) {
	t.Run("sent", func(t *testing.T) {
		srv, last := recordingServer(t, http.StatusOK)
		m := MessageRequest{Embeds: []EmbedRequest{{Title: "Welcome"}}}
		if err := NewService(testClient(t, srv, "t")).SendMessage(t.Context(), 9, m); err != nil {
			t.Fatalf("SendMessage = %v, want nil", err)
		}
		if got := last(); got.method != http.MethodPost || got.path != "/api/v10/channels/9/messages" || got.body != `{"embeds":[{"title":"Welcome"}]}` {
			t.Fatalf("request = %+v, want the embed posted to channel 9", got)
		}
	})
	t.Run("forbidden", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			http.Error(w, `{"message": "Missing Access", "code": 50001}`, http.StatusForbidden)
		}))
		defer srv.Close()
		err := NewService(testClient(t, srv, "t")).SendMessage(t.Context(), 9, MessageRequest{Content: "hi"})
		apiErr, ok := errors.AsType[*APIError](err)
		if !ok || apiErr.Status != http.StatusForbidden || apiErr.Code != 50001 {
			t.Fatalf("SendMessage = %v, want an *APIError with 403 and code 50001", err)
		}
		if !strings.Contains(err.Error(), "POST /channels/{channel}/messages: 403 Forbidden") {
			t.Fatalf("SendMessage = %q, want the route and status in the text", err)
		}
	})
}

// jsonServer answers every request with this status and body, and gives the
// last request it received.
func jsonServer(t *testing.T, status int, body string) (*httptest.Server, func() recordedRequest) {
	t.Helper()
	var (
		mu  sync.Mutex
		got recordedRequest
	)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		mu.Lock()
		got = recordedRequest{r.Method, r.URL.Path, r.Header.Get("Content-Type"), string(b)}
		mu.Unlock()
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	return srv, func() recordedRequest {
		mu.Lock()
		defer mu.Unlock()
		return got
	}
}

func TestServiceGuildMember(t *testing.T) {
	tests := []struct {
		name, body string
		pending    bool
	}{
		{"pending left out", `{"user": {"id": "500"}, "roles": ["41771983423143936", "7"], "joined_at": "2026-01-01T00:00:00Z"}`, false},
		{"has accepted the rules", `{"roles": ["41771983423143936", "7"], "pending": false}`, false},
		{"hasn't yet", `{"roles": ["41771983423143936", "7"], "pending": true}`, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			srv, last := jsonServer(t, http.StatusOK, tt.body)
			got, err := NewService(testClient(t, srv, "t")).GuildMember(t.Context(), 300, 500)
			if err != nil || !slices.Equal(got.RoleIDs, []int64{41771983423143936, 7}) || got.Pending != tt.pending {
				t.Fatalf("GuildMember = %+v, %v; want both roles, pending %v", got, err, tt.pending)
			}
			if r := last(); r.method != http.MethodGet || r.path != "/api/v10/guilds/300/members/500" {
				t.Errorf("request = %s %s, want GET of member 500", r.method, r.path)
			}
		})
	}
}

func TestServiceGuildRoles(t *testing.T) {
	srv, last := jsonServer(t, http.StatusOK, `[
		{"id": "300", "name": "@everyone", "position": 0, "permissions": "1024", "managed": false},
		{"id": "9", "name": "Cube Crafter", "position": 4, "permissions": "268435456", "managed": true, "tags": {"bot_id": "900"}}
	]`)
	got, err := NewService(testClient(t, srv, "t")).GuildRoles(t.Context(), 300)
	want := []Role{{ID: 300, Permissions: PermissionViewChannel}, {ID: 9, Permissions: PermissionManageRoles, Position: 4}}
	if err != nil || !slices.Equal(got, want) {
		t.Fatalf("GuildRoles = %+v, %v; want %+v", got, err, want)
	}
	if r := last(); r.method != http.MethodGet || r.path != "/api/v10/guilds/300/roles" {
		t.Errorf("request = %s %s, want GET of the roles", r.method, r.path)
	}
}

// The role is sent with no permissions: left out, it would get @everyone's.
func TestServiceCreateRole(t *testing.T) {
	srv, last := jsonServer(t, http.StatusOK, `{"id": "41771983423143937", "name": "Sub-20", "permissions": "0", "position": 1}`)
	id, err := NewService(testClient(t, srv, "t")).CreateRole(t.Context(), 300, "Sub-20")
	if err != nil || id != 41771983423143937 {
		t.Fatalf("CreateRole = %d, %v; want the new role's ID", id, err)
	}
	want := recordedRequest{http.MethodPost, "/api/v10/guilds/300/roles", "application/json", `{"name":"Sub-20","permissions":"0"}`}
	if got := last(); got != want {
		t.Errorf("request = %+v, want %+v", got, want)
	}

	srv, _ = jsonServer(t, http.StatusOK, `{}`)
	if id, err := NewService(testClient(t, srv, "t")).CreateRole(t.Context(), 300, "Sub-20"); err == nil {
		t.Errorf("CreateRole = %d with no ID in the answer, want an error", id)
	}
}

// The calls that answer 204 with no body.
func TestServiceRoleChanges(t *testing.T) {
	tests := []struct {
		name         string
		do           func(context.Context, *Service) error
		method, path string
	}{
		{"add", func(ctx context.Context, s *Service) error { return s.AddMemberRole(ctx, 300, 500, 9) },
			http.MethodPut, "/api/v10/guilds/300/members/500/roles/9"},
		{"remove", func(ctx context.Context, s *Service) error { return s.RemoveMemberRole(ctx, 300, 500, 9) },
			http.MethodDelete, "/api/v10/guilds/300/members/500/roles/9"},
		{"delete", func(ctx context.Context, s *Service) error { return s.DeleteRole(ctx, 300, 9) },
			http.MethodDelete, "/api/v10/guilds/300/roles/9"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			srv, last := recordingServer(t, http.StatusNoContent)
			if err := tt.do(t.Context(), NewService(testClient(t, srv, "t"))); err != nil {
				t.Fatalf("err = %v, want nil", err)
			}
			if got := last(); got.method != tt.method || got.path != tt.path || got.body != "" {
				t.Errorf("request = %+v, want %s %s with no body", got, tt.method, tt.path)
			}
		})
	}
}

// Each reason Discord gives for refusing a call about roles matches its own
// error and no other. The answers are fakes with the codes of Discord's list.
func TestServiceRoleErrors(t *testing.T) {
	all := []error{usecase.ErrMissingPermission, usecase.ErrUnknownGuild, usecase.ErrUnknownMember, usecase.ErrUnknownRole,
		usecase.ErrTooManyRoles, usecase.ErrRateLimited, usecase.ErrRecipientUnreachable}
	tests := []struct {
		name   string
		status int
		body   string
		want   error // nil for none of all
	}{
		{"missing permissions", http.StatusForbidden, `{"message": "Missing Permissions", "code": 50013}`, usecase.ErrMissingPermission},
		{"missing access", http.StatusForbidden, `{"message": "Missing Access", "code": 50001}`, usecase.ErrMissingPermission},
		{"any other 403", http.StatusForbidden, `{"message": "Two factor is required", "code": 60003}`, usecase.ErrMissingPermission},
		{"unknown guild", http.StatusNotFound, `{"message": "Unknown Guild", "code": 10004}`, usecase.ErrUnknownGuild},
		{"unknown member", http.StatusNotFound, `{"message": "Unknown Member", "code": 10007}`, usecase.ErrUnknownMember},
		{"unknown role", http.StatusNotFound, `{"message": "Unknown Role", "code": 10011}`, usecase.ErrUnknownRole},
		{"250 roles", http.StatusBadRequest, `{"message": "Maximum number of guild roles reached (250)", "code": 30005}`, usecase.ErrTooManyRoles},
		{"an outage", http.StatusServiceUnavailable, `upstream connect error`, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			srv, _ := jsonServer(t, tt.status, tt.body)
			err := NewService(testClient(t, srv, "t")).AddMemberRole(t.Context(), 300, 500, 9)
			if err == nil || !strings.Contains(err.Error(), "PUT /guilds/{guild}/members/{user}/roles/{role}: "+strconv.Itoa(tt.status)) {
				t.Fatalf("err = %v, want the route and status %d", err, tt.status)
			}
			for _, e := range all {
				if got := errors.Is(err, e); got != (e == tt.want) {
					t.Errorf("matches %q: %v, want %v", e, got, e == tt.want)
				}
			}
		})
	}
}
