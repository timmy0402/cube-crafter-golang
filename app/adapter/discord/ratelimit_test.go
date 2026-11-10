package discord

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestParseRoute(t *testing.T) {
	tests := []struct {
		method, path string
		want         route
	}{
		{"GET", "/api/v10/gateway/bot", route{key: "GET /gateway/bot"}},
		{"POST", "/api/v10/channels/123/messages", route{key: "POST /channels/:id/messages", major: "123"}},
		{"DELETE", "/api/v10/guilds/456/members/789", route{key: "DELETE /guilds/:id/members/:id", major: "456"}},
		{"PUT", "/api/v10/applications/111/commands", route{key: "PUT /applications/:id/commands"}},
		{"POST", "/api/v10/interactions/222/aBc-1/callback",
			route{key: "POST /interactions/:id/:token/callback", major: "222", interaction: true}},
		{"PATCH", "/api/v10/webhooks/111/aBc-1/messages/@original",
			route{key: "PATCH /webhooks/:id/:token/messages/@original", major: "111/aBc-1", interaction: true}},
	}
	for _, tt := range tests {
		if got := parseRoute(tt.method, tt.path); got != tt.want {
			t.Errorf("parseRoute(%s %s) = %+v, want %+v", tt.method, tt.path, got, tt.want)
		}
	}
}

func TestDoWaitsForUsedUpBucket(t *testing.T) {
	const resetAfter = 200 * time.Millisecond
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("X-RateLimit-Bucket", "abc")
		w.Header().Set("X-RateLimit-Remaining", "0")
		w.Header().Set("X-RateLimit-Reset-After", fmt.Sprint(resetAfter.Seconds()))
	}))
	defer srv.Close()
	c := testClient(t, srv, "t")

	get(t, c, "/channels/1/messages")
	start := time.Now()
	get(t, c, "/channels/1/messages")
	if d := time.Since(start); d < resetAfter*8/10 {
		t.Fatalf("second request went out after %v, want a wait of about %v for the reset", d, resetAfter)
	}

	// Another channel has its own limit.
	start = time.Now()
	get(t, c, "/channels/2/messages")
	if d := time.Since(start); d > resetAfter/2 {
		t.Fatalf("request to another channel waited %v, want no wait", d)
	}
}

func TestDoRetriesAfter429(t *testing.T) {
	const retryAfter = 100 * time.Millisecond
	const payload = `{"content":"hi"}`
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := calls.Add(1)
		if body, _ := io.ReadAll(r.Body); string(body) != payload {
			t.Errorf("attempt %d sent body %q, want %q", n, body, payload)
		}
		if n == 1 {
			w.Header().Set("X-RateLimit-Scope", "user")
			w.WriteHeader(http.StatusTooManyRequests)
			fmt.Fprintf(w, `{"message": "You are being rate limited.", "retry_after": %v, "global": false}`, retryAfter.Seconds())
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
	if d := time.Since(start); d < retryAfter*8/10 {
		t.Fatalf("retried after %v, want a wait of about %v", d, retryAfter)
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

func TestGlobal429HoldsBackAllButInteractions(t *testing.T) {
	l := newRateLimiter()
	r := parseRoute("GET", "/api/v10/gateway/bot")
	b, err := l.acquire(t.Context(), r)
	if err != nil {
		t.Fatal(err)
	}
	resp := &http.Response{
		StatusCode: http.StatusTooManyRequests,
		Header:     http.Header{},
		Body:       io.NopCloser(strings.NewReader(`{"message": "You are being rate limited.", "retry_after": 1, "global": true}`)),
	}
	resp.Header.Set("X-RateLimit-Global", "true")
	resp.Header.Set("X-RateLimit-Scope", "global")
	l.update(r, b, resp)
	l.release(b)

	ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer cancel()
	if _, err := l.acquire(ctx, parseRoute("POST", "/api/v10/channels/1/messages")); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("acquire on another route = %v, want it held back until the deadline", err)
	}

	start := time.Now()
	cb, err := l.acquire(t.Context(), parseRoute("POST", "/api/v10/interactions/1/aBc/callback"))
	if err != nil {
		t.Fatal(err)
	}
	l.release(cb)
	if d := time.Since(start); d > 100*time.Millisecond {
		t.Fatalf("interaction callback waited %v, want no wait", d)
	}
}

func TestIdleBucketsAreDropped(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("X-RateLimit-Bucket", "h")
		w.Header().Set("X-RateLimit-Remaining", "4")
		w.Header().Set("X-RateLimit-Reset-After", "0")
	}))
	defer srv.Close()
	c := testClient(t, srv, "t")

	for i := range 3 {
		get(t, c, fmt.Sprintf("/webhooks/1/token-%d/messages/@original", i))
	}
	time.Sleep(5 * time.Millisecond) // past every reset time
	c.limits.mu.Lock()
	c.limits.lastSweep = time.Time{} // due for a sweep
	c.limits.mu.Unlock()
	get(t, c, "/gateway/bot")

	c.limits.mu.Lock()
	defer c.limits.mu.Unlock()
	for key := range c.limits.buckets {
		if strings.Contains(key, "token-") {
			t.Errorf("bucket %q survived the sweep", key)
		}
	}
}

// get sends GET path through c and fails the test on a transport error.
func get(t *testing.T, c *Client, path string) {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, apiURL+path, nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
}
