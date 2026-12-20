package botlist

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

const testToken = "secret-dbl-token"

func TestPostStats(t *testing.T) {
	var method, path, auth, contentType, body string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		method, path, auth, contentType, body = r.Method, r.URL.Path, r.Header.Get("Authorization"), r.Header.Get("Content-Type"), string(b)
		_, _ = w.Write([]byte(`{"success": true}`))
	}))
	defer srv.Close()
	c := NewClient(srv.Client(), 1197268536918278236, testToken)
	c.baseURL = srv.URL + "/api/v1"

	if err := c.PostStats(t.Context(), 42); err != nil {
		t.Fatalf("PostStats = %v, want nil", err)
	}
	if method != http.MethodPost || path != "/api/v1/bots/1197268536918278236/stats" {
		t.Errorf("request = %s %s, want POST /api/v1/bots/1197268536918278236/stats", method, path)
	}
	if auth != testToken || contentType != "application/json" {
		t.Errorf("headers: Authorization %q, Content-Type %q; want the raw token and JSON", auth, contentType)
	}
	if body != `{"guilds":42}` {
		t.Errorf("body = %s, want {\"guilds\":42}", body)
	}
}

func TestPostStatsErrorHidesToken(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, `{"message": "Unauthorized"}`, http.StatusUnauthorized)
	}))
	defer srv.Close()
	c := NewClient(srv.Client(), 1, testToken)
	c.baseURL = srv.URL

	err := c.PostStats(t.Context(), 42)
	if err == nil || !strings.Contains(err.Error(), "401") || !strings.Contains(err.Error(), route) {
		t.Fatalf("PostStats = %v, want a 401 error naming the route", err)
	}
	if strings.Contains(err.Error(), testToken) {
		t.Fatalf("PostStats = %v, want the token left out", err)
	}
}
