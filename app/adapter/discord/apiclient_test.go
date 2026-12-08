package discord

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestGetGatewayBotSendsAuthenticatedRequest(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/api/v10/gateway/bot" {
			t.Errorf("request = %s %s, want GET /api/v10/gateway/bot", r.Method, r.URL.Path)
		}
		if got := r.Header.Get("Authorization"); got != "Bot secret" {
			t.Errorf("Authorization = %q, want %q", got, "Bot secret")
		}
		if got := r.Header.Get("User-Agent"); !strings.HasPrefix(got, "DiscordBot (") {
			t.Errorf("User-Agent = %q, want DiscordBot (url, version)", got)
		}
	}))
	defer srv.Close()

	resp, err := testClient(t, srv, "secret").GetGatewayBot(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
}

func TestCreateInteractionResponse(t *testing.T) {
	srv, last := recordingServer(t, http.StatusNoContent)
	body := InteractionCallbackRequest{
		Type: CallbackChannelMessage,
		Data: &MessageRequest{Content: "hi", Flags: MessageFlagEphemeral},
	}

	resp, err := testClient(t, srv, "t").CreateInteractionResponse(t.Context(), 123, "tok-en", body)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	want := recordedRequest{
		method:      http.MethodPost,
		path:        "/api/v10/interactions/123/tok-en/callback",
		contentType: "application/json",
		body:        `{"type":4,"data":{"content":"hi","flags":64}}`,
	}
	if got := last(); got != want {
		t.Fatalf("request = %+v, want %+v", got, want)
	}
}

func TestBulkOverwriteCommands(t *testing.T) {
	cmds := []ApplicationCommandRequest{{Name: "help", Description: "View all available commands", Type: CommandChatInput}}
	const wantBody = `[{"name":"help","description":"View all available commands","type":1}]`
	tests := []struct {
		name     string
		call     func(*Client) (*http.Response, error)
		wantPath string
	}{
		{"global", func(c *Client) (*http.Response, error) {
			return c.BulkOverwriteGlobalCommands(t.Context(), 1, cmds)
		}, "/api/v10/applications/1/commands"},
		{"guild", func(c *Client) (*http.Response, error) {
			return c.BulkOverwriteGuildCommands(t.Context(), 1, 2, cmds)
		}, "/api/v10/applications/1/guilds/2/commands"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			srv, last := recordingServer(t, http.StatusOK)
			resp, err := tt.call(testClient(t, srv, "t"))
			if err != nil {
				t.Fatal(err)
			}
			resp.Body.Close()
			want := recordedRequest{method: http.MethodPut, path: tt.wantPath, contentType: "application/json", body: wantBody}
			if got := last(); got != want {
				t.Fatalf("request = %+v, want %+v", got, want)
			}
		})
	}
}

func TestCreateInteractionResponseResendsBodyAfter429(t *testing.T) {
	var (
		calls  atomic.Int32
		mu     sync.Mutex
		bodies []string
	)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := calls.Add(1)
		body, _ := io.ReadAll(r.Body)
		mu.Lock()
		bodies = append(bodies, string(body))
		mu.Unlock()
		if n == 1 {
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = w.Write([]byte(`{"message": "You are being rate limited.", "retry_after": 0.01, "global": false}`))
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	defer srv.Close()

	body := InteractionCallbackRequest{Type: CallbackChannelMessage, Data: &MessageRequest{Content: "hi"}}
	resp, err := testClient(t, srv, "t").CreateInteractionResponse(t.Context(), 1, "tok", body)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent || calls.Load() != 2 {
		t.Fatalf("got %d after %d attempts, want 204 after 2", resp.StatusCode, calls.Load())
	}
	mu.Lock()
	defer mu.Unlock()
	if len(bodies) != 2 || bodies[0] == "" || bodies[1] != bodies[0] {
		t.Fatalf("bodies = %q, want the same body sent twice", bodies)
	}
}

func TestNewClientDefaultsHTTPClient(t *testing.T) {
	if c := NewClient(nil, "t"); c.HTTPClient != http.DefaultClient {
		t.Fatal("NewClient(nil, …) did not fall back to http.DefaultClient")
	}
}

func TestDoRetriesAfter429(t *testing.T) {
	const wait = 100 * time.Millisecond
	tests := []struct {
		name  string
		write func(w http.ResponseWriter)
	}{
		{"retry_after in body", func(w http.ResponseWriter) {
			w.WriteHeader(http.StatusTooManyRequests)
			fmt.Fprintf(w, `{"message": "You are being rate limited.", "retry_after": %v, "global": false}`, wait.Seconds())
		}},
		{"Retry-After header from Cloudflare", func(w http.ResponseWriter) {
			w.Header().Set("Retry-After", fmt.Sprint(wait.Seconds()))
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = w.Write([]byte("<html>error 1015</html>"))
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			const payload = `{"content":"hi"}`
			var calls atomic.Int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				n := calls.Add(1)
				if body, _ := io.ReadAll(r.Body); string(body) != payload {
					t.Errorf("attempt %d sent body %q, want %q", n, body, payload)
				}
				if n == 1 {
					tt.write(w)
				}
			}))
			defer srv.Close()
			c := testClient(t, srv, "t")

			req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, apiURL+"/channels/1/messages", strings.NewReader(payload))
			if err != nil {
				t.Fatal(err)
			}
			start := time.Now()
			resp, err := c.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			resp.Body.Close()
			if resp.StatusCode != http.StatusOK || calls.Load() != 2 {
				t.Fatalf("got %d after %d attempts, want 200 after 2", resp.StatusCode, calls.Load())
			}
			if d := time.Since(start); d < wait*8/10 {
				t.Fatalf("retried after %v, want a wait of about %v", d, wait)
			}
		})
	}
}

func TestDoReturns429AfterMaxRetries(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls.Add(1)
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message": "You are being rate limited.", "retry_after": 0.01, "global": false}`))
	}))
	defer srv.Close()
	c := testClient(t, srv, "t")

	resp, err := c.GetGatewayBot(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusTooManyRequests || calls.Load() != maxRetries+1 {
		t.Fatalf("got %d after %d attempts, want 429 after %d", resp.StatusCode, calls.Load(), maxRetries+1)
	}
	if body, _ := io.ReadAll(resp.Body); !strings.Contains(string(body), "retry_after") {
		t.Fatalf("429 body = %q, want it still readable", body)
	}
}

func TestDoStopsWaitingWhenContextEnds(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message": "You are being rate limited.", "retry_after": 60, "global": true}`))
	}))
	defer srv.Close()
	c := testClient(t, srv, "t")

	ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer cancel()
	if _, err := c.GetGatewayBot(ctx); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("GetGatewayBot = %v, want the wait cut short by the deadline", err)
	}
}
