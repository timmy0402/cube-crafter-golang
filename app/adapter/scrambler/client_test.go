package scrambler

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"cubecrafter/app/domain/puzzle"
	"cubecrafter/app/usecase"
)

// oneScramble is an answer with one scramble and the link to its picture.
const oneScramble = `{"scrambles": [{"scramble": "R U", "images": {"png": "/v1/puzzles/333/image.png?scramble=R%20U"}}]}`

// One asks for a scramble, then for the picture its answer links to. A megaminx
// scramble holds "++" and line breaks, so this also shows that the link's
// escaping reaches the Scrambler unchanged.
func TestOne(t *testing.T) {
	fake := &fakeScrambler{scrambles: fixture(t, "scrambles_minx.json"), picture: testPicture}
	got, err := testClient(t, fake, 0).One(t.Context(), puzzle.Megaminx)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(got.Text, "R-- D++ R++ D-- ") || strings.Count(got.Text, "\n") != 6 {
		t.Errorf("scramble = %q, want the fixture's seven lines", got.Text)
	}
	if picture, err := base64.StdEncoding.DecodeString(got.Image); err != nil || string(picture) != testPicture {
		t.Errorf("image = %q (%v), want the picture in base64", got.Image, err)
	}

	requests := fake.requests()
	if len(requests) != 2 || requests[0] != "GET /v1/puzzles/minx/scrambles?count=1" {
		t.Fatalf("requests = %q, want one for a scramble, then one for its picture", requests)
	}
	target, ok := strings.CutPrefix(requests[1], "GET /v1/puzzles/minx/image.png?")
	if !ok {
		t.Fatalf("second request = %q, want the picture", requests[1])
	}
	q, err := url.ParseQuery(target)
	if err != nil {
		t.Fatal(err)
	}
	if q.Get("scramble") != got.Text || q.Get("width") != "500" {
		t.Errorf("picture asked for with scramble %q and width %q, want %q and 500", q.Get("scramble"), q.Get("width"), got.Text)
	}
}

// A Square-1's picture is twice as high as it is wide.
func TestSquare1PictureIsNarrower(t *testing.T) {
	fake := &fakeScrambler{scrambles: oneScramble, picture: testPicture}
	if _, err := testClient(t, fake, 0).One(t.Context(), puzzle.Square1); err != nil {
		t.Fatal(err)
	}
	if requests := fake.requests(); len(requests) != 2 || !strings.HasSuffix(requests[1], "&width=250") {
		t.Errorf("requests = %q, want the picture asked for 250 wide", requests)
	}
}

func TestMany(t *testing.T) {
	fake := &fakeScrambler{scrambles: fixture(t, "scrambles_222.json")}
	got, err := testClient(t, fake, 0).Many(t.Context(), puzzle.Cube2, 3)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"F R2 U' R' U2 R' U2 R2 F' U' R'", "F2 U' R U2 R' U' F' U' F R U'", "R F R2 F' U' F' R2 F U' R U'"}
	if !slices.Equal(got, want) {
		t.Errorf("scrambles = %q, want %q", got, want)
	}
	if requests := fake.requests(); !slices.Equal(requests, []string{"GET /v1/puzzles/222/scrambles?count=3"}) {
		t.Errorf("requests = %q, want one for three 2x2 scrambles and none for a picture", requests)
	}
}

// A 5xx is retried five times: a sixth success is enough.
func TestRetriesServerErrors(t *testing.T) {
	fake := &fakeScrambler{scrambles: fixture(t, "scrambles_222.json"), statuses: []int{500, 502, 503, 504, 500}}
	if _, err := testClient(t, fake, 0).Many(t.Context(), puzzle.Cube2, 3); err != nil {
		t.Fatal(err)
	}
	if n := len(fake.requests()); n != 6 {
		t.Errorf("sent %d requests, want 6", n)
	}
}

// A picture that fails is asked for again on its own, for the same scramble.
func TestRetriesThePictureAlone(t *testing.T) {
	fake := &fakeScrambler{scrambles: oneScramble, picture: testPicture, statuses: []int{200, 503}}
	if _, err := testClient(t, fake, 0).One(t.Context(), puzzle.Cube3); err != nil {
		t.Fatal(err)
	}
	const picture = "GET /v1/puzzles/333/image.png?scramble=R%20U&width=500"
	want := []string{"GET /v1/puzzles/333/scrambles?count=1", picture, picture}
	if requests := fake.requests(); !slices.Equal(requests, want) {
		t.Errorf("requests = %q, want %q", requests, want)
	}
}

func TestGivesUpAfterFiveRetries(t *testing.T) {
	fake := &fakeScrambler{statuses: slices.Repeat([]int{http.StatusBadGateway}, 10)}
	_, err := testClient(t, fake, 0).One(t.Context(), puzzle.Cube3)
	if !errors.Is(err, usecase.ErrScramblerUnavailable) {
		t.Fatalf("err = %v, want ErrScramblerUnavailable", err)
	}
	const route = "GET /v1/puzzles/333/scrambles?count=1"
	e, ok := errors.AsType[*Error](err)
	if !ok || e.Status != http.StatusBadGateway || e.Route != route {
		t.Errorf("err = %#v, want a *Error for %s with status 502", err, route)
	}
	if !strings.Contains(err.Error(), "upstream trouble") {
		t.Errorf("err = %q, want the response body in it", err)
	}
	if n := len(fake.requests()); n != 6 {
		t.Errorf("sent %d requests, want 6", n)
	}
}

// A 4xx means the request itself is wrong: sending it again won't help.
func TestDoesNotRetryClientErrors(t *testing.T) {
	fake := &fakeScrambler{statuses: []int{http.StatusBadRequest}}
	_, err := testClient(t, fake, 0).Many(t.Context(), puzzle.Cube3, 5)
	if !errors.Is(err, usecase.ErrScramblerUnavailable) {
		t.Fatalf("err = %v, want ErrScramblerUnavailable", err)
	}
	if n := len(fake.requests()); n != 1 {
		t.Errorf("sent %d requests, want 1", n)
	}
}

// Only a 400 that says why is a refusal of the user's moves. Every other
// failure is the Scrambler's or the request's, and a 400 is never sent again.
func TestGetMovesRefused(t *testing.T) {
	const reason = "Not a valid 3x3x3 Cube scramble: move 3, Q, is unknown or can't be done there"
	long := strings.Repeat("Q", 5000)
	tests := []struct {
		name     string
		status   int
		body     string
		detail   string // of the MovesError; empty when the error is an *Error
		requests int
	}{
		{"a 400 with a detail", 400, `{"detail": "` + reason + `", "status": 400, "title": "Bad Request"}`, reason, 1},
		{"a detail longer than an Error repeats", 400, `{"detail": "` + long + `"}`, long, 1},
		{"a 400 without a detail", 400, `{"status": 400, "error": "Bad Request", "path": "/v1/puzzles/333/solution"}`, "", 1},
		{"a 400 with a blank detail", 400, `{"detail": " "}`, "", 1},
		{"a 400 that isn't JSON", 400, "<html>oops</html>", "", 1},
		{"a 404 with a detail", 404, `{"detail": "There is no puzzle 334."}`, "", 1},
		{"a 503 with a detail", 503, `{"detail": "busy"}`, "", 6},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fake := &fakeScrambler{statuses: slices.Repeat([]int{tt.status}, 10), failure: tt.body}
			err := testClient(t, fake, 0).getMoves(t.Context(), "GET /moves", "/moves?scramble=R+U+Q", func(io.Reader) error {
				t.Error("a failed answer was decoded")
				return nil
			})
			moves, refused := errors.AsType[*usecase.MovesError](err)
			if refused != (tt.detail != "") {
				t.Fatalf("err = %v, want a MovesError: %v", err, tt.detail != "")
			}
			if refused && moves.Detail != tt.detail {
				t.Errorf("detail = %q, want %q", moves.Detail, tt.detail)
			}
			if errors.Is(err, usecase.ErrScramblerUnavailable) == refused {
				t.Errorf("err = %v, want it to match ErrScramblerUnavailable only when no moves are refused", err)
			}
			if n := len(fake.requests()); n != tt.requests {
				t.Errorf("sent %d requests, want %d", n, tt.requests)
			}
		})
	}
}

// The scramble reaches the Scrambler as the user gave it: a bare "+" would mean
// a space.
func TestSolution(t *testing.T) {
	fake := &fakeScrambler{solution: `{"puzzle":"333","solution":"F U2 R'"}`}
	const scramble = "R++ U2' D--\nF & B"
	got, err := testClient(t, fake, 0).Solution(t.Context(), puzzle.Cube3, scramble)
	if err != nil || got != "F U2 R'" {
		t.Fatalf("Solution = %q, %v; want F U2 R'", got, err)
	}
	requests := fake.requests()
	if len(requests) != 1 {
		t.Fatalf("requests = %q, want 1", requests)
	}
	query, ok := strings.CutPrefix(requests[0], "GET /v1/puzzles/333/solution?")
	if !ok {
		t.Fatalf("request = %q, want a 3x3 solution", requests[0])
	}
	q, err := url.ParseQuery(query)
	if err != nil {
		t.Fatal(err)
	}
	if len(q) != 1 || q.Get("scramble") != scramble {
		t.Errorf("query = %v, want only the scramble %q", q, scramble)
	}
}

// An empty solution is an answer: the scramble leaves the puzzle solved. An
// answer with no solution in it is a failure, and isn't asked for again.
func TestSolutionAnswers(t *testing.T) {
	tests := []struct {
		name string
		body string
		ok   bool
	}{
		{"already solved", `{"puzzle":"333","solution":""}`, true},
		{"no solution", `{"puzzle":"333"}`, false},
		{"a null solution", `{"puzzle":"333","solution":null}`, false},
		{"not JSON", "<html>oops</html>", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fake := &fakeScrambler{solution: tt.body}
			got, err := testClient(t, fake, 0).Solution(t.Context(), puzzle.Cube3, "R R'")
			if got != "" || (err == nil) != tt.ok {
				t.Errorf("Solution = %q, %v; want an empty one, and success: %v", got, err, tt.ok)
			}
			if !tt.ok && !errors.Is(err, usecase.ErrScramblerUnavailable) {
				t.Errorf("err = %v, want ErrScramblerUnavailable", err)
			}
			if n := len(fake.requests()); n != 1 {
				t.Errorf("sent %d requests, want 1", n)
			}
		})
	}
}

// A refused scramble is a MovesError. A failure's error names the call without
// the scramble, since it goes in the log.
func TestSolutionErrors(t *testing.T) {
	fake := &fakeScrambler{statuses: []int{400}, failure: `{"detail": "move 3, Q, is unknown or can't be done there"}`}
	_, err := testClient(t, fake, 0).Solution(t.Context(), puzzle.Cube3, "R U Q")
	if moves, ok := errors.AsType[*usecase.MovesError](err); !ok || moves.Detail != "move 3, Q, is unknown or can't be done there" {
		t.Errorf("err = %v, want a MovesError with the Scrambler's detail", err)
	}

	fake = &fakeScrambler{statuses: slices.Repeat([]int{http.StatusBadGateway}, 6)}
	_, err = testClient(t, fake, 0).Solution(t.Context(), puzzle.Cube3, "R U Q")
	e, ok := errors.AsType[*Error](err)
	if !ok || e.Route != "GET /v1/puzzles/333/solution" || !errors.Is(err, usecase.ErrScramblerUnavailable) {
		t.Errorf("err = %#v, want an *Error for GET /v1/puzzles/333/solution", err)
	}
	if n := len(fake.requests()); n != 6 {
		t.Errorf("sent %d requests, want 6: a 502 is sent again", n)
	}
}

// One and Many send no moves of a user's, so a 400 with a detail is a failure
// like any other.
func TestScramblesNeverRefuseMoves(t *testing.T) {
	fake := &fakeScrambler{statuses: []int{400, 400}, failure: `{"detail": "count must be between 1 and 25"}`}
	c := testClient(t, fake, 0)
	_, oneErr := c.One(t.Context(), puzzle.Cube3)
	_, manyErr := c.Many(t.Context(), puzzle.Cube3, 5)
	for _, err := range []error{oneErr, manyErr} {
		if _, ok := errors.AsType[*usecase.MovesError](err); ok || !errors.Is(err, usecase.ErrScramblerUnavailable) {
			t.Errorf("err = %v, want ErrScramblerUnavailable and no MovesError", err)
		}
	}
}

// The moves reach the Scrambler as they are: in an address, a bare "+" means a
// space, so a megaminx's "R++" must be escaped. Its answer comes back.
func TestCheck(t *testing.T) {
	const (
		scramble = "R++ D-- U'\nR-- D++ U"
		solution = "U' D-- R++ U D++ R--"
	)
	for _, solved := range []bool{true, false} {
		fake := &fakeScrambler{check: fmt.Sprintf(`{"puzzle": "minx", "solved": %v}`, solved)}
		got, err := testClient(t, fake, 0).Check(t.Context(), puzzle.Megaminx, scramble, solution)
		if err != nil {
			t.Fatal(err)
		}
		if got != solved {
			t.Errorf("solved = %v, want %v", got, solved)
		}

		requests := fake.requests()
		if len(requests) != 1 {
			t.Fatalf("requests = %q, want one", requests)
		}
		query, ok := strings.CutPrefix(requests[0], "GET /v1/puzzles/minx/check?")
		if !ok {
			t.Fatalf("request = %q, want a check of a megaminx", requests[0])
		}
		q, err := url.ParseQuery(query)
		if err != nil {
			t.Fatal(err)
		}
		if q.Get("scramble") != scramble || q.Get("solution") != solution {
			t.Errorf("checked scramble %q and solution %q, want %q and %q", q.Get("scramble"), q.Get("solution"), scramble, solution)
		}
	}
}

// An answer that doesn't say whether it is solved is a failure, not "not
// solved". The error names the call without the user's moves.
func TestCheckUnusableAnswer(t *testing.T) {
	for _, body := range []string{`{"puzzle": "333"}`, `{"puzzle": "333", "solved": null}`, `{"solved": "yes"}`, `<html>oops</html>`, ``} {
		t.Run(body, func(t *testing.T) {
			fake := &fakeScrambler{check: body}
			_, err := testClient(t, fake, 0).Check(t.Context(), puzzle.Cube3, "R U", "U' R'")
			if !errors.Is(err, usecase.ErrScramblerUnavailable) {
				t.Fatalf("err = %v, want ErrScramblerUnavailable", err)
			}
			if e, ok := errors.AsType[*Error](err); !ok || e.Route != "GET /v1/puzzles/333/check" {
				t.Errorf("err = %#v, want a *Error whose route leaves the moves out", err)
			}
			if n := len(fake.requests()); n != 1 {
				t.Errorf("sent %d requests, want 1", n)
			}
		})
	}
}

func TestCheckRefusedMoves(t *testing.T) {
	const reason = "Not a valid 3x3x3 Cube solution: move 3, M9, is unknown or can't be done there"
	fake := &fakeScrambler{statuses: []int{400}, failure: `{"detail": "` + reason + `"}`}
	_, err := testClient(t, fake, 0).Check(t.Context(), puzzle.Cube3, "R", "R' U M9")
	if refused, ok := errors.AsType[*usecase.MovesError](err); !ok || refused.Detail != reason {
		t.Errorf("err = %v, want a MovesError with the Scrambler's reason", err)
	}
}

func TestCheckInvalidPuzzle(t *testing.T) {
	fake := &fakeScrambler{check: `{"solved": true}`}
	if _, err := testClient(t, fake, 0).Check(t.Context(), puzzle.Puzzle(0), "R", "R'"); !errors.Is(err, usecase.ErrScramblerUnavailable) {
		t.Errorf("err = %v, want ErrScramblerUnavailable", err)
	}
	if n := len(fake.requests()); n != 0 {
		t.Errorf("sent %d requests, want 0", n)
	}
}

func TestRetriesFailedConnections(t *testing.T) {
	var calls atomic.Int32
	c := clientFor(t, &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
		calls.Add(1)
		return nil, errors.New("connection reset by peer")
	})}, "http://scrambler.test")
	_, err := c.One(t.Context(), puzzle.Cube3)
	if !errors.Is(err, usecase.ErrScramblerUnavailable) {
		t.Fatalf("err = %v, want ErrScramblerUnavailable", err)
	}
	if n := calls.Load(); n != 6 {
		t.Errorf("sent %d requests, want 6", n)
	}
}

// A timeout isn't retried: it would make the user wait as long again.
func TestTimeoutIsNotRetried(t *testing.T) {
	var requests atomic.Int32
	c := testClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		select {
		case <-r.Context().Done():
		case <-time.After(5 * time.Second):
		}
	}), 50*time.Millisecond)

	_, err := c.One(t.Context(), puzzle.Cube3)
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
	fake := &fakeScrambler{statuses: []int{http.StatusServiceUnavailable}}
	c := testClient(t, fake, 0)
	c.backoff = time.Hour
	ctx, cancel := context.WithCancel(t.Context())
	time.AfterFunc(50*time.Millisecond, cancel)

	_, err := c.One(ctx, puzzle.Cube3)
	if !errors.Is(err, context.Canceled) || !errors.Is(err, usecase.ErrScramblerUnavailable) {
		t.Fatalf("err = %v, want context.Canceled and ErrScramblerUnavailable", err)
	}
	if n := len(fake.requests()); n != 1 {
		t.Errorf("sent %d requests, want 1", n)
	}
}

// One fails on an answer it can't use, and doesn't send the request again. A
// picture that isn't a PNG counts: the daily challenge would store it.
func TestOneBadResponses(t *testing.T) {
	tests := []struct {
		name      string
		scrambles string
		picture   string
		requests  int
	}{
		{"not JSON", "<html>oops</html>", testPicture, 1},
		{"no scramble", `{"scrambles": []}`, testPicture, 1},
		{"a blank scramble", `{"scrambles": [{"scramble": " ", "images": {"png": "/x.png?scramble="}}]}`, testPicture, 1},
		{"no link to a picture", `{"scrambles": [{"scramble": "R U"}]}`, testPicture, 1},
		{"a picture that isn't a PNG", oneScramble, "<svg/>", 2},
		{"an empty picture", oneScramble, "", 2},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fake := &fakeScrambler{scrambles: tt.scrambles, picture: tt.picture}
			got, err := testClient(t, fake, 0).One(t.Context(), puzzle.Cube3)
			if !errors.Is(err, usecase.ErrScramblerUnavailable) {
				t.Fatalf("One = %+v, %v, want ErrScramblerUnavailable", got, err)
			}
			if n := len(fake.requests()); n != tt.requests {
				t.Errorf("sent %d requests, want %d", n, tt.requests)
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
		{"fewer than asked", `{"scrambles": [{"scramble": "R U"}, {"scramble": "F D"}]}`, 3},
		{"more than asked", `{"scrambles": [{"scramble": "R U"}, {"scramble": "F D"}, {"scramble": "L B"}]}`, 2},
		{"a blank scramble", `{"scrambles": [{"scramble": "R U"}, {"scramble": ""}]}`, 2},
		{"a scramble of spaces", `{"scrambles": [{"scramble": " \n "}, {"scramble": "R U"}]}`, 2},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fake := &fakeScrambler{scrambles: tt.body}
			got, err := testClient(t, fake, 0).Many(t.Context(), puzzle.Cube3, tt.n)
			if !errors.Is(err, usecase.ErrScramblerUnavailable) {
				t.Fatalf("Many = %q, %v, want ErrScramblerUnavailable", got, err)
			}
			if n := len(fake.requests()); n != 1 {
				t.Errorf("sent %d requests, want 1", n)
			}
		})
	}
}

// blockingClient returns a Client whose requests for 2x2 scrambles wait until
// release gives a value or is closed, or their context ends. Every other
// request is answered at once. started counts the 2x2 requests.
func blockingClient(t *testing.T) (c *Client, started *atomic.Int32, release chan struct{}) {
	t.Helper()
	started, release = new(atomic.Int32), make(chan struct{})
	c = clientFor(t, &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		body := oneScramble
		switch {
		case strings.HasSuffix(r.URL.Path, "/image.png"):
			body = testPicture
		case strings.Contains(r.URL.Path, "/222/"):
			started.Add(1)
			select {
			case <-release:
			case <-r.Context().Done():
				return nil, r.Context().Err()
			}
		}
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(body))}, nil
	})}, "http://scrambler.test")
	return c, started, release
}

// Two calls of Many run at once and a third waits for one of them to end, while
// One goes straight through.
func TestManyRunsTwoAtATime(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c, started, release := blockingClient(t)
		var wg sync.WaitGroup
		for range 3 {
			wg.Go(func() {
				if _, err := c.Many(t.Context(), puzzle.Cube2, 1); err != nil {
					t.Errorf("Many = %v", err)
				}
			})
		}
		synctest.Wait()
		if n := started.Load(); n != 2 {
			t.Errorf("%d calls of Many are running, want 2", n)
		}
		if _, err := c.One(t.Context(), puzzle.Cube3); err != nil {
			t.Errorf("One while two calls of Many run = %v", err)
		}

		release <- struct{}{}
		synctest.Wait()
		if n := started.Load(); n != 3 {
			t.Errorf("%d calls of Many started after one ended, want 3", n)
		}
		close(release)
		wg.Wait()
	})
}

// A call of Many that waits for its turn ends when its context does, or at
// Stop, without a request.
func TestManyStopsWaitingForItsTurn(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c, started, _ := blockingClient(t)
		many := func(ctx context.Context) <-chan error {
			done := make(chan error, 1)
			go func() {
				_, err := c.Many(ctx, puzzle.Cube2, 1)
				done <- err
			}()
			synctest.Wait()
			return done
		}
		running := []<-chan error{many(t.Context()), many(t.Context())}
		ctx, cancel := context.WithCancel(t.Context())
		cancelled := many(ctx)
		waiting := many(t.Context())

		cancel()
		if err := <-cancelled; !errors.Is(err, context.Canceled) || !errors.Is(err, usecase.ErrScramblerUnavailable) {
			t.Errorf("the cancelled call = %v, want context.Canceled and ErrScramblerUnavailable", err)
		}
		c.Stop()
		for _, done := range append(running, waiting) {
			if err := <-done; !errors.Is(err, ErrStopped) || !errors.Is(err, usecase.ErrScramblerUnavailable) {
				t.Errorf("a call after Stop = %v, want ErrStopped and ErrScramblerUnavailable", err)
			}
		}
		if n := started.Load(); n != 2 {
			t.Errorf("%d calls sent a request, want only the 2 that had their turn", n)
		}
	})
}

func TestInvalidPuzzleSendsNothing(t *testing.T) {
	fake := &fakeScrambler{}
	c := testClient(t, fake, 0)
	if _, err := c.One(t.Context(), 0); err == nil {
		t.Error("One(invalid puzzle) succeeded")
	}
	if _, err := c.Many(t.Context(), 0, 1); err == nil {
		t.Error("Many(invalid puzzle) succeeded")
	}
	if _, err := c.Solution(t.Context(), 0, "R"); err == nil {
		t.Error("Solution(invalid puzzle) succeeded")
	}
	if requests := fake.requests(); len(requests) != 0 {
		t.Errorf("sent %q, want nothing", requests)
	}
}

// Stop cuts short a call that is waiting on a slow Scrambler, so its command
// can still answer before the bot exits.
func TestStopCutsShortACallInFlight(t *testing.T) {
	arrived := make(chan struct{})
	c := testClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(arrived)
		<-r.Context().Done() // a Scrambler that never answers
	}), 0)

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
	fake := &fakeScrambler{scrambles: oneScramble, picture: testPicture}
	c := testClient(t, fake, 0)
	c.Stop()
	c.Stop() // a second Stop is harmless

	if _, err := c.One(t.Context(), puzzle.Cube3); !errors.Is(err, ErrStopped) {
		t.Errorf("One after Stop = %v, want ErrStopped", err)
	}
	if _, err := c.Many(t.Context(), puzzle.Cube3, 2); !errors.Is(err, ErrStopped) || !errors.Is(err, usecase.ErrScramblerUnavailable) {
		t.Errorf("Many after Stop = %v, want ErrStopped and ErrScramblerUnavailable", err)
	}
	if requests := fake.requests(); len(requests) != 0 {
		t.Errorf("sent %q, want nothing", requests)
	}
}

// Case asks for a scramble that leads to the case, then for the 3x3 picture its
// answer links to.
func TestCase(t *testing.T) {
	fake := &fakeScrambler{scrambles: fixture(t, "trainer_pll.json"), picture: testPicture}
	got, err := testClient(t, fake, 0).Case(t.Context(), "pll", "T")
	if err != nil {
		t.Fatal(err)
	}
	const moves = "B' L' B2 R' U2 F2 L' F2 L F2 R' F2 U2 R2 B' R2 U2 R2 U2"
	if got.ID != "T" || got.Scramble.Text != moves {
		t.Errorf("case = %q with %q, want T with the fixture's scramble", got.ID, got.Scramble.Text)
	}
	if picture, err := base64.StdEncoding.DecodeString(got.Scramble.Image); err != nil || string(picture) != testPicture {
		t.Errorf("image = %q (%v), want the picture in base64", got.Scramble.Image, err)
	}
	want := []string{
		"GET /v1/trainer/pll/scrambles?count=1&case=T",
		"GET /v1/puzzles/333/image.png?scramble=" + strings.ReplaceAll(url.PathEscape(moves), "'", "%27") + "&width=500",
	}
	if requests := fake.requests(); !slices.Equal(requests, want) {
		t.Errorf("requests = %q, want %q", requests, want)
	}
}

// Without a case, any case is a good answer.
func TestCaseRandom(t *testing.T) {
	fake := &fakeScrambler{scrambles: fixture(t, "trainer_pll.json"), picture: testPicture}
	got, err := testClient(t, fake, 0).Case(t.Context(), "pll", "")
	if err != nil || got.ID != "T" {
		t.Fatalf("Case = %q, %v; want the T that was answered", got.ID, err)
	}
	if requests := fake.requests(); requests[0] != "GET /v1/trainer/pll/scrambles?count=1" {
		t.Errorf("first request = %q, want one that names no case", requests[0])
	}
}

// Case fails on an answer it can't use, and doesn't send the request again.
func TestCaseBadResponses(t *testing.T) {
	const one = `{"case": {"id": "T"}, "scramble": "R U", "images": {"png": "/v1/puzzles/333/image.png?scramble=R%20U"}}`
	tests := []struct {
		name      string
		scrambles string
		picture   string
		requests  int
	}{
		{"not JSON", "<html>oops</html>", testPicture, 1},
		{"no scramble", `{"scrambles": []}`, testPicture, 1},
		{"two scrambles", `{"scrambles": [` + one + `, ` + one + `]}`, testPicture, 1},
		{"a blank scramble", `{"scrambles": [{"case": {"id": "T"}, "scramble": " ", "images": {"png": "/x.png?scramble="}}]}`, testPicture, 1},
		{"no case", `{"scrambles": [{"scramble": "R U", "images": {"png": "/x.png?scramble=R%20U"}}]}`, testPicture, 1},
		{"another case", `{"scrambles": [{"case": {"id": "Y"}, "scramble": "R U", "images": {"png": "/x.png?scramble=R%20U"}}]}`, testPicture, 1},
		{"no link to a picture", `{"scrambles": [{"case": {"id": "T"}, "scramble": "R U"}]}`, testPicture, 1},
		{"a picture that isn't a PNG", `{"scrambles": [` + one + `]}`, "<svg/>", 2},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fake := &fakeScrambler{scrambles: tt.scrambles, picture: tt.picture}
			got, err := testClient(t, fake, 0).Case(t.Context(), "pll", "T")
			if !errors.Is(err, usecase.ErrScramblerUnavailable) {
				t.Fatalf("Case = %+v, %v, want ErrScramblerUnavailable", got, err)
			}
			if n := len(fake.requests()); n != tt.requests {
				t.Errorf("sent %d requests, want %d", n, tt.requests)
			}
		})
	}
}
