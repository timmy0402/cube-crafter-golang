package botlist

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"cubecrafter/app/adapter/discord"
)

const testToken = "secret-dbl-token"

// Each call has its own path, body and Authorization format.
func TestPosts(t *testing.T) {
	cmds := []discord.ApplicationCommandRequest{
		{Name: "help", Description: "View all available commands", Type: discord.CommandChatInput},
		{Name: "reminder", Description: "Daily reminders", Type: discord.CommandChatInput, Options: []discord.CommandOptionRequest{
			{Type: discord.OptionSubCommand, Name: "set", Description: "Set it", Options: []discord.CommandOptionRequest{
				{Type: discord.OptionString, Name: "time", Description: "When", Required: true},
			}},
		}},
	}
	tests := []struct {
		name     string
		post     func(context.Context, *Client) error
		wantPath string
		wantAuth string
		wantBody string
	}{
		{
			"stats: the raw token",
			func(ctx context.Context, c *Client) error { return c.PostStats(ctx, 42) },
			"/api/v1/bots/1197268536918278236/stats",
			testToken,
			`{"guilds":42}`,
		},
		{
			"commands: the token after Bot",
			func(ctx context.Context, c *Client) error { return c.PostCommands(ctx, cmds) },
			"/api/v1/bots/1197268536918278236/commands",
			"Bot " + testToken,
			`[{"name":"help","description":"View all available commands","type":1},` +
				`{"name":"reminder","description":"Daily reminders","type":1,"options":[` +
				`{"type":1,"name":"set","description":"Set it","options":[` +
				`{"type":3,"name":"time","description":"When","required":true}]}]}]`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var method, path, auth, contentType, body string
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				b, _ := io.ReadAll(r.Body)
				method, path, auth, contentType, body = r.Method, r.URL.Path, r.Header.Get("Authorization"), r.Header.Get("Content-Type"), string(b)
				_, _ = w.Write([]byte(`{"success": true}`))
			}))
			defer srv.Close()
			c := NewClient(srv.Client(), 1197268536918278236, testToken)
			c.baseURL = srv.URL + "/api/v1"

			if err := tt.post(t.Context(), c); err != nil {
				t.Fatalf("post = %v, want nil", err)
			}
			if method != http.MethodPost || path != tt.wantPath {
				t.Errorf("request = %s %s, want POST %s", method, path, tt.wantPath)
			}
			if auth != tt.wantAuth || contentType != "application/json" {
				t.Errorf("headers: Authorization %q, Content-Type %q; want %q and JSON", auth, contentType, tt.wantAuth)
			}
			if body != tt.wantBody {
				t.Errorf("body = %s\nwant   %s", body, tt.wantBody)
			}
		})
	}
}

func TestErrorsHideToken(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, `{"message": "Unauthorized"}`, http.StatusUnauthorized)
	}))
	defer srv.Close()
	c := NewClient(srv.Client(), 1, testToken)
	c.baseURL = srv.URL

	tests := []struct {
		route string
		err   error
	}{
		{statsRoute, c.PostStats(t.Context(), 42)},
		{commandsRoute, c.PostCommands(t.Context(), nil)},
	}
	for _, tt := range tests {
		if tt.err == nil || !strings.Contains(tt.err.Error(), "401") || !strings.Contains(tt.err.Error(), tt.route) {
			t.Errorf("%s = %v, want a 401 error naming the route", tt.route, tt.err)
			continue
		}
		if strings.Contains(tt.err.Error(), testToken) {
			t.Errorf("%s = %v, want the token left out", tt.route, tt.err)
		}
	}
}
