package discord

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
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
