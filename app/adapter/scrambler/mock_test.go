package scrambler

import (
	"cmp"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// testPicture is what the fake Scrambler answers for a picture.
const testPicture = pngSignature + "the rest of the picture"

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// fixture returns a response the Scrambler gave, saved in testdata.
func fixture(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// fakeScrambler answers a request for a picture with picture, one for a solution
// with solution, one to check a solution with check, and any other with
// scrambles. It gives its first requests the statuses in statuses,
// in order, and every later one a 200. A failed answer's body is failure, or
// "upstream trouble" when that is empty.
type fakeScrambler struct {
	scrambles string
	picture   string
	solution  string
	check     string
	statuses  []int
	failure   string

	mu   sync.Mutex
	urls []string // the path and query of each request
}

func (f *fakeScrambler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	n := len(f.urls)
	f.urls = append(f.urls, r.Method+" "+r.URL.RequestURI())
	f.mu.Unlock()

	if n < len(f.statuses) && f.statuses[n] != http.StatusOK {
		w.WriteHeader(f.statuses[n])
		w.Write([]byte(cmp.Or(f.failure, "upstream trouble")))
		return
	}
	switch {
	case strings.HasSuffix(r.URL.Path, "/image.png"):
		w.Write([]byte(f.picture))
	case strings.HasSuffix(r.URL.Path, "/solution"):
		w.Write([]byte(f.solution))
	case strings.HasSuffix(r.URL.Path, "/check"):
		w.Write([]byte(f.check))
	default:
		w.Write([]byte(f.scrambles))
	}
}

// requests returns the requests so far, such as "GET /v1/puzzles".
func (f *fakeScrambler) requests() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.urls)
}

// testClient returns a Client whose requests go to handler, with a timeout of
// timeout (0 for none) and a short backoff.
func testClient(t *testing.T, handler http.Handler, timeout time.Duration) *Client {
	t.Helper()
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	return clientFor(t, &http.Client{Timeout: timeout}, srv.URL)
}

// clientFor returns a Client for the Scrambler at address, with a short
// backoff.
func clientFor(t *testing.T, httpClient *http.Client, address string) *Client {
	t.Helper()
	u, err := url.Parse(address)
	if err != nil {
		t.Fatal(err)
	}
	c := NewClient(httpClient, u)
	c.backoff = time.Millisecond
	return c
}
