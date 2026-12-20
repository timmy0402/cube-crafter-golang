package topgg

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

const testToken = "secret-topgg-token"

func TestPostStats(t *testing.T) {
	var method, path, auth, contentType, body string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		method, path, auth, contentType, body = r.Method, r.URL.Path, r.Header.Get("Authorization"), r.Header.Get("Content-Type"), string(b)
		w.WriteHeader(http.StatusNoContent)
	}))
	defer srv.Close()
	c := NewClient(srv.Client(), testToken)
	c.url = srv.URL + "/api/v1/projects/@me/metrics"

	if err := c.PostStats(t.Context(), 42); err != nil {
		t.Fatalf("PostStats = %v, want nil", err)
	}
	if method != http.MethodPatch || path != "/api/v1/projects/@me/metrics" {
		t.Errorf("request = %s %s, want PATCH /api/v1/projects/@me/metrics", method, path)
	}
	if auth != "Bearer "+testToken || contentType != "application/json" {
		t.Errorf("headers: Authorization %q, Content-Type %q; want the Bearer token and JSON", auth, contentType)
	}
	if body != `{"server_count":42}` {
		t.Errorf("body = %s, want {\"server_count\":42}", body)
	}
}

func TestPostStatsErrorHidesToken(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, `{"title": "Invalid token"}`, http.StatusUnauthorized)
	}))
	defer srv.Close()
	c := NewClient(srv.Client(), testToken)
	c.url = srv.URL

	err := c.PostStats(t.Context(), 42)
	if err == nil || !strings.Contains(err.Error(), "401") || !strings.Contains(err.Error(), route) {
		t.Fatalf("PostStats = %v, want a 401 error naming the route", err)
	}
	if strings.Contains(err.Error(), testToken) {
		t.Fatalf("PostStats = %v, want the token left out", err)
	}
}
