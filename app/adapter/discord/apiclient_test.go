package discord

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// testClient returns a Client whose requests go to srv instead of discord.com,
// keeping the real path, so tests see exactly what Discord would.
func testClient(t *testing.T, srv *httptest.Server, token string) *Client {
	t.Helper()
	target, err := url.Parse(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	base := srv.Client().Transport
	return NewClient(&http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		r = r.Clone(r.Context())
		r.URL.Scheme, r.URL.Host = target.Scheme, target.Host
		return base.RoundTrip(r)
	})}, token)
}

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
