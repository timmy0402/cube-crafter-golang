package discord

import (
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync"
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

// recordedRequest is what a test server received.
type recordedRequest struct {
	method, path, contentType, body string
}

// recordingServer answers every request with status. The returned func gives
// the last request it received.
func recordingServer(t *testing.T, status int) (*httptest.Server, func() recordedRequest) {
	t.Helper()
	var (
		mu  sync.Mutex
		got recordedRequest
	)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		mu.Lock()
		got = recordedRequest{r.Method, r.URL.Path, r.Header.Get("Content-Type"), string(body)}
		mu.Unlock()
		w.WriteHeader(status)
	}))
	t.Cleanup(srv.Close)
	return srv, func() recordedRequest {
		mu.Lock()
		defer mu.Unlock()
		return got
	}
}
