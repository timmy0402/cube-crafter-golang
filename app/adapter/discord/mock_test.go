package discord

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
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

// testGuildID is the guild every member test asks about.
const testGuildID = 300

// memberServer serves GET /guilds/300/members for a guild whose members have
// these user IDs, in ascending order, paging as Discord does: at most limit
// members, all with a user ID above after, lowest first. The returned func
// gives the query of every request, in order.
func memberServer(t *testing.T, ids []int64) (*httptest.Server, func() []url.Values) {
	t.Helper()
	var (
		mu      sync.Mutex
		queries []url.Values
	)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/api/v10/guilds/300/members" {
			t.Errorf("request = %s %s, want GET /api/v10/guilds/300/members", r.Method, r.URL.Path)
			http.NotFound(w, r)
			return
		}
		q := r.URL.Query()
		mu.Lock()
		queries = append(queries, q)
		mu.Unlock()
		limit, _ := strconv.Atoi(q.Get("limit"))
		after, _ := strconv.ParseInt(q.Get("after"), 10, 64)
		var page []string
		for _, id := range ids {
			if id > after && len(page) < limit {
				page = append(page, fmt.Sprintf(`{"user": {"id": "%d", "username": "u%d"}, "roles": [], "joined_at": "2026-01-01T00:00:00Z"}`, id, id))
			}
		}
		_, _ = fmt.Fprintf(w, "[%s]", strings.Join(page, ","))
	}))
	t.Cleanup(srv.Close)
	return srv, func() []url.Values {
		mu.Lock()
		defer mu.Unlock()
		return queries
	}
}

// fakeGuildSource is a GuildSource that answers from names and ids, or with
// err, and counts its calls. When gate is set, GuildMemberIDs signals entered
// and then waits for gate to close, or for its context to end. gateGuild,
// when not 0, limits the gate to that guild. Set the gate before starting any
// call.
type fakeGuildSource struct {
	names     map[int64]string
	ids       map[int64][]int64
	gate      chan struct{}
	gateGuild int64

	mu        sync.Mutex
	err       error
	nameCalls int
	idCalls   int
	entered   chan struct{}
}

func (f *fakeGuildSource) GuildName(_ context.Context, guildID int64) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.nameCalls++
	return f.names[guildID], f.err
}

func (f *fakeGuildSource) GuildMemberIDs(ctx context.Context, guildID int64) ([]int64, error) {
	f.mu.Lock()
	f.idCalls++
	err := f.err
	f.mu.Unlock()
	if f.gate != nil && (f.gateGuild == 0 || f.gateGuild == guildID) {
		f.entered <- struct{}{}
		select {
		case <-f.gate:
		case <-ctx.Done():
			return nil, context.Cause(ctx)
		}
	}
	return f.ids[guildID], err
}

// setErr makes every later call fail with err, or succeed for nil.
func (f *fakeGuildSource) setErr(err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.err = err
}

// calls returns how many times each method was called.
func (f *fakeGuildSource) calls() (names, ids int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.nameCalls, f.idCalls
}
