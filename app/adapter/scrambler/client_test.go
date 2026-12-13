package scrambler

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"cubecrafter/app/domain/puzzle"
	"cubecrafter/app/usecase"
)

// fixture returns a response the Scrambler gave, saved in testdata.
func fixture(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// server answers each request with the next of statuses and body for a 200
// (the last status repeats), counting the requests and recording the last.
func server(t *testing.T, body []byte, statuses ...int) (srv *httptest.Server, requests *atomic.Int32, last func() *http.Request) {
	t.Helper()
	requests = new(atomic.Int32)
	var lastReq atomic.Pointer[http.Request]
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := int(requests.Add(1))
		lastReq.Store(r)
		status := statuses[min(n, len(statuses))-1]
		w.WriteHeader(status)
		if status == http.StatusOK {
			w.Write(body)
		} else {
			w.Write([]byte("upstream trouble"))
		}
	}))
	t.Cleanup(srv.Close)
	return srv, requests, lastReq.Load
}

func TestOne(t *testing.T) {
	srv, requests, last := server(t, fixture(t, "get_scramble.json"), http.StatusOK)
	got, err := testClient(t, srv, 0).One(t.Context(), puzzle.Cube3)
	if err != nil {
		t.Fatal(err)
	}
	if got.Text != "R B' U D R' F2 B' R B' U F2 B' R2 D2 B' D2 B' U2 R'" {
		t.Errorf("scramble = %q", got.Text)
	}
	if !strings.HasPrefix(got.Image, "iVBORw0KGgo") {
		t.Errorf("image = %.20q…, want a base64 PNG", got.Image)
	}
	r := last()
	if r.Method != http.MethodGet || r.URL.Path != "/scrambler-api/GetScramble" || r.URL.RawQuery != "puzzle=THREE" {
		t.Errorf("request = %s %s?%s, want GET /scrambler-api/GetScramble?puzzle=THREE", r.Method, r.URL.Path, r.URL.RawQuery)
	}
	if n := requests.Load(); n != 1 {
		t.Errorf("sent %d requests, want 1", n)
	}
}

func TestMany(t *testing.T) {
	srv, _, last := server(t, fixture(t, "get_relay.json"), http.StatusOK)
	got, err := testClient(t, srv, 0).Many(t.Context(), puzzle.Cube2, 3)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"U' R' F U R2 U2 R' U' R' F' U", "U2 R U2 R' U R' F2 U' F R U2", "F U2 F U' R U2 R U' R2 U' F"}
	if !slices.Equal(got, want) {
		t.Errorf("scrambles = %q, want %q", got, want)
	}
	r := last()
	if r.URL.Path != "/scrambler-api/GetRelay" || r.URL.Query().Get("puzzle") != "TWO" || r.URL.Query().Get("count") != "3" {
		t.Errorf("request = %s?%s, want /scrambler-api/GetRelay with puzzle=TWO and count=3", r.URL.Path, r.URL.RawQuery)
	}
}

// A 5xx is retried twice: a third success is enough.
func TestRetriesServerErrors(t *testing.T) {
	srv, requests, _ := server(t, fixture(t, "get_scramble.json"), 500, 503, 200)
	if _, err := testClient(t, srv, 0).One(t.Context(), puzzle.Cube3); err != nil {
		t.Fatal(err)
	}
	if n := requests.Load(); n != 3 {
		t.Errorf("sent %d requests, want 3", n)
	}
}

func TestGivesUpAfterTwoRetries(t *testing.T) {
	srv, requests, _ := server(t, nil, http.StatusBadGateway)
	_, err := testClient(t, srv, 0).One(t.Context(), puzzle.Cube3)
	if !errors.Is(err, usecase.ErrScramblerUnavailable) {
		t.Fatalf("err = %v, want ErrScramblerUnavailable", err)
	}
	e, ok := errors.AsType[*Error](err)
	if !ok || e.Status != http.StatusBadGateway || e.Route != "GET /GetScramble?puzzle=THREE" {
		t.Errorf("err = %#v, want a *Error for GET /GetScramble?puzzle=THREE with status 502", err)
	}
	if !strings.Contains(err.Error(), "upstream trouble") {
		t.Errorf("err = %q, want the response body in it", err)
	}
	if n := requests.Load(); n != 3 {
		t.Errorf("sent %d requests, want 3", n)
	}
}

// A 4xx means the request itself is wrong: sending it again won't help.
func TestDoesNotRetryClientErrors(t *testing.T) {
	srv, requests, _ := server(t, nil, http.StatusBadRequest)
	_, err := testClient(t, srv, 0).Many(t.Context(), puzzle.Cube3, 5)
	if !errors.Is(err, usecase.ErrScramblerUnavailable) {
		t.Fatalf("err = %v, want ErrScramblerUnavailable", err)
	}
	if n := requests.Load(); n != 1 {
		t.Errorf("sent %d requests, want 1", n)
	}
}

func TestRetriesFailedConnections(t *testing.T) {
	var calls atomic.Int32
	c := NewClient(&http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
		calls.Add(1)
		return nil, errors.New("connection reset by peer")
	})})
	c.backoff = time.Millisecond
	_, err := c.One(t.Context(), puzzle.Cube3)
	if !errors.Is(err, usecase.ErrScramblerUnavailable) {
		t.Fatalf("err = %v, want ErrScramblerUnavailable", err)
	}
	if n := calls.Load(); n != 3 {
		t.Errorf("sent %d requests, want 3", n)
	}
}

// A timeout isn't retried: it would make the user wait as long again.
func TestTimeoutIsNotRetried(t *testing.T) {
	var requests atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		select {
		case <-r.Context().Done():
		case <-time.After(5 * time.Second):
		}
	}))
	t.Cleanup(srv.Close)

	_, err := testClient(t, srv, 50*time.Millisecond).One(t.Context(), puzzle.Cube3)
	if !errors.Is(err, usecase.ErrScramblerUnavailable) {
		t.Fatalf("err = %v, want ErrScramblerUnavailable", err)
	}
	// Depending on which fires first, the client's timeout comes back as
	// net/http's "Client.Timeout exceeded" error or as the request context's
	// "context deadline exceeded". Both match context.DeadlineExceeded.
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("err = %q, want a timeout (context.DeadlineExceeded)", err)
	}
	if n := requests.Load(); n != 1 {
		t.Errorf("sent %d requests, want 1", n)
	}
}

// A cancelled context ends the wait between retries.
func TestCancelDuringBackoff(t *testing.T) {
	srv, requests, _ := server(t, nil, http.StatusServiceUnavailable)
	c := testClient(t, srv, 0)
	c.backoff = time.Hour
	ctx, cancel := context.WithCancel(t.Context())
	time.AfterFunc(50*time.Millisecond, cancel)

	_, err := c.One(ctx, puzzle.Cube3)
	if !errors.Is(err, context.Canceled) || !errors.Is(err, usecase.ErrScramblerUnavailable) {
		t.Fatalf("err = %v, want context.Canceled and ErrScramblerUnavailable", err)
	}
	if n := requests.Load(); n != 1 {
		t.Errorf("sent %d requests, want 1", n)
	}
}

func TestBadResponses(t *testing.T) {
	tests := []struct {
		name string
		body string
	}{
		{"not JSON", "<html>oops</html>"},
		{"no scramble", `{"image": "iVBOR"}`},
		{"no image", `{"scramble": "R U"}`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			srv, requests, _ := server(t, []byte(tt.body), http.StatusOK)
			_, err := testClient(t, srv, 0).One(t.Context(), puzzle.Cube3)
			if !errors.Is(err, usecase.ErrScramblerUnavailable) {
				t.Fatalf("err = %v, want ErrScramblerUnavailable", err)
			}
			if n := requests.Load(); n != 1 {
				t.Errorf("sent %d requests, want 1", n)
			}
		})
	}
}

// Many fails unless it gets exactly the scrambles it asked for, none blank,
// and doesn't send the request again.
func TestManyBadResponses(t *testing.T) {
	tests := []struct {
		name string
		body string
		n    int
	}{
		{"no scrambles", `{"scrambles": []}`, 2},
		{"fewer than asked", `{"scrambles": ["R U", "F D"]}`, 3},
		{"more than asked", `{"scrambles": ["R U", "F D", "L B"]}`, 2},
		{"a blank scramble", `{"scrambles": ["R U", ""]}`, 2},
		{"a scramble of spaces", `{"scrambles": [" \n ", "R U"]}`, 2},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			srv, requests, _ := server(t, []byte(tt.body), http.StatusOK)
			got, err := testClient(t, srv, 0).Many(t.Context(), puzzle.Cube3, tt.n)
			if !errors.Is(err, usecase.ErrScramblerUnavailable) {
				t.Fatalf("Many = %q, %v, want ErrScramblerUnavailable", got, err)
			}
			if n := requests.Load(); n != 1 {
				t.Errorf("sent %d requests, want 1", n)
			}
		})
	}
}

func TestInvalidPuzzleSendsNothing(t *testing.T) {
	srv, requests, _ := server(t, nil, http.StatusOK)
	c := testClient(t, srv, 0)
	if _, err := c.One(t.Context(), 0); err == nil {
		t.Error("One(invalid puzzle) succeeded")
	}
	if _, err := c.Many(t.Context(), 0, 1); err == nil {
		t.Error("Many(invalid puzzle) succeeded")
	}
	if n := requests.Load(); n != 0 {
		t.Errorf("sent %d requests, want 0", n)
	}
}

// Stop cuts short a call that is waiting on a slow Scrambler, so its command
// can still answer before the bot exits.
func TestStopCutsShortACallInFlight(t *testing.T) {
	arrived := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(arrived)
		<-r.Context().Done() // a Scrambler that never answers
	}))
	t.Cleanup(srv.Close)
	c := testClient(t, srv, 0)

	done := make(chan error, 1)
	go func() {
		_, err := c.One(t.Context(), puzzle.Cube3)
		done <- err
	}()
	<-arrived
	c.Stop()

	select {
	case err := <-done:
		if !errors.Is(err, ErrStopped) || !errors.Is(err, usecase.ErrScramblerUnavailable) {
			t.Fatalf("err = %v, want ErrStopped and ErrScramblerUnavailable", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the call was still waiting 5 s after Stop")
	}
}

// After Stop, a call fails at once without a request.
func TestStopRefusesLaterCalls(t *testing.T) {
	srv, requests, _ := server(t, fixture(t, "get_scramble.json"), http.StatusOK)
	c := testClient(t, srv, 0)
	c.Stop()
	c.Stop() // a second Stop is harmless

	if _, err := c.One(t.Context(), puzzle.Cube3); !errors.Is(err, ErrStopped) {
		t.Errorf("One after Stop = %v, want ErrStopped", err)
	}
	if _, err := c.Many(t.Context(), puzzle.Cube3, 2); !errors.Is(err, ErrStopped) || !errors.Is(err, usecase.ErrScramblerUnavailable) {
		t.Errorf("Many after Stop = %v, want ErrStopped and ErrScramblerUnavailable", err)
	}
	if n := requests.Load(); n != 0 {
		t.Errorf("sent %d requests, want 0", n)
	}
}
