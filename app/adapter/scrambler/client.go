// Package scrambler is the client for the Scrambler, the HTTP API that makes
// scrambles and their pictures.
package scrambler

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"cubecrafter/app/domain/puzzle"
	"cubecrafter/app/usecase"
)

// baseURL is where the Scrambler's endpoints live. They need no key.
const baseURL = "https://scrambler-api-apim.azure-api.net/scrambler-api"

// Timeout is how long one request to the Scrambler may take. The Scrambler is
// an Azure Function: its first call after a quiet spell starts it, which took
// 27 s when measured on 2026-12-13 (later calls took under 1 s). A shorter
// timeout would fail those calls, and a timeout isn't retried.
const Timeout = 60 * time.Second

const (
	// maxRetries is how many times a request is sent again after a 5xx or a
	// failed connection.
	maxRetries = 2
	// retryBackoff is the wait before the first retry. It doubles each time.
	retryBackoff = 250 * time.Millisecond
	// maxBodyBytes caps how much of a response is read. A scramble with its
	// picture is under 50 KB.
	maxBodyBytes = 1 << 20
)

// ErrStopped is the cause of every call that Stop cut short or refused.
var ErrStopped = errors.New("scrambler: stopped for shutdown")

// Client calls the Scrambler. It satisfies usecase.ScrambleSource.
type Client struct {
	httpClient *http.Client
	backoff    time.Duration
	stopped    context.Context // done once Stop is called
	stop       context.CancelCauseFunc
}

var _ usecase.ScrambleSource = (*Client)(nil)

// NewClient returns a client that sends its requests with httpClient. A nil
// httpClient uses one with Timeout.
func NewClient(httpClient *http.Client) *Client {
	if httpClient == nil {
		httpClient = &http.Client{Timeout: Timeout}
	}
	stopped, stop := context.WithCancelCause(context.Background())
	return &Client{httpClient: httpClient, backoff: retryBackoff, stopped: stopped, stop: stop}
}

// Stop cuts short every call in flight and makes later calls fail at once,
// each with an error that wraps ErrStopped and usecase.ErrScramblerUnavailable.
// The bot calls it during shutdown: a command still waiting on the Scrambler
// then answers that it failed, before the process exits, instead of leaving
// its "thinking…" reply unanswered. Stop may be called more than once.
func (c *Client) Stop() { c.stop(ErrStopped) }

// Error is a failed call to the Scrambler. errors.Is matches it with
// usecase.ErrScramblerUnavailable, and with its cause.
type Error struct {
	Route  string // the call, such as "GET /GetScramble?puzzle=THREE"
	Status int    // the HTTP status, or 0 if there was no usable response
	Err    error
}

func (e *Error) Error() string { return "scrambler: " + e.Route + ": " + e.Err.Error() }

func (e *Error) Unwrap() []error { return []error{e.Err, usecase.ErrScramblerUnavailable} }

// getScrambleResponse is the body of GET /GetScramble.
type getScrambleResponse struct {
	Scramble string `json:"scramble"`
	Image    string `json:"image"` // base64 PNG
}

// getRelayResponse is the body of GET /GetRelay.
type getRelayResponse struct {
	Scrambles []string `json:"scrambles"`
}

// One returns a scramble of p with its picture: GET /GetScramble.
func (c *Client) One(ctx context.Context, p puzzle.Puzzle) (usecase.Scramble, error) {
	q := url.Values{"puzzle": {p.ScrambleCode()}}
	route := "GET /GetScramble?" + q.Encode()
	if p.ScrambleCode() == "" {
		return usecase.Scramble{}, &Error{Route: route, Err: fmt.Errorf("no scramble code for %v", p)}
	}
	var r getScrambleResponse
	if err := c.get(ctx, route, "/GetScramble", q, &r); err != nil {
		return usecase.Scramble{}, err
	}
	if r.Scramble == "" || r.Image == "" {
		return usecase.Scramble{}, &Error{Route: route, Status: http.StatusOK, Err: errors.New("response has no scramble or no image")}
	}
	return usecase.Scramble{Text: r.Scramble, Image: r.Image}, nil
}

// Many returns n scrambles of p, without pictures: GET /GetRelay. A response
// that doesn't hold exactly n scrambles, or holds a blank one, is a failure:
// the caller asked for n, and a message of blank lines can't be sent.
func (c *Client) Many(ctx context.Context, p puzzle.Puzzle, n int) ([]string, error) {
	q := url.Values{"puzzle": {p.ScrambleCode()}, "count": {strconv.Itoa(n)}}
	route := "GET /GetRelay?" + q.Encode()
	if p.ScrambleCode() == "" {
		return nil, &Error{Route: route, Err: fmt.Errorf("no scramble code for %v", p)}
	}
	var r getRelayResponse
	if err := c.get(ctx, route, "/GetRelay", q, &r); err != nil {
		return nil, err
	}
	if len(r.Scrambles) != n {
		return nil, &Error{Route: route, Status: http.StatusOK, Err: fmt.Errorf("response has %d scrambles, asked for %d", len(r.Scrambles), n)}
	}
	if i := slices.IndexFunc(r.Scrambles, func(s string) bool { return strings.TrimSpace(s) == "" }); i >= 0 {
		return nil, &Error{Route: route, Status: http.StatusOK, Err: fmt.Errorf("scramble %d of %d is blank", i+1, n)}
	}
	return r.Scrambles, nil
}

// get sends GET path?q and decodes a 200 response's JSON body into out. It
// sends the request again after a 5xx or a failed connection, up to maxRetries
// times, waiting a little longer each time. Stop ends it at any point.
func (c *Client) get(ctx context.Context, route, path string, q url.Values, out any) error {
	if c.stopped.Err() != nil {
		return &Error{Route: route, Err: context.Cause(c.stopped)}
	}
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	unwatch := context.AfterFunc(c.stopped, func() { cancel(context.Cause(c.stopped)) })
	defer unwatch()

	u := baseURL + path + "?" + q.Encode()
	var last *Error
	for attempt := range maxRetries + 1 {
		if attempt > 0 {
			if sleep(ctx, c.backoff<<(attempt-1)) != nil {
				return &Error{Route: route, Status: last.Status, Err: context.Cause(ctx)}
			}
		}
		retry, err := c.try(ctx, u, out)
		if err == nil {
			return nil
		}
		err.Route = route
		if !retry {
			return err
		}
		last = err
	}
	return last
}

// try sends one request. retry reports whether a failure is worth sending the
// request again for.
func (c *Client) try(ctx context.Context, u string, out any) (retry bool, _ *Error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return false, &Error{Err: err}
	}
	resp, err := c.httpClient.Do(req)
	if err != nil {
		// A cancelled ctx or a timeout isn't retried: the caller has given up
		// (or Stop was called), or another wait as long would make the user
		// wait twice.
		if ue, ok := errors.AsType[*url.Error](err); ok {
			err = ue.Err
		}
		if ctx.Err() != nil {
			return false, &Error{Err: context.Cause(ctx)}
		}
		ne, isNet := errors.AsType[net.Error](err)
		timeout := isNet && ne.Timeout()
		return !timeout, &Error{Err: err}
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return resp.StatusCode >= 500, &Error{
			Status: resp.StatusCode,
			Err:    fmt.Errorf("%s: %s", resp.Status, body),
		}
	}
	if err := json.UnmarshalRead(io.LimitReader(resp.Body, maxBodyBytes), out); err != nil {
		return false, &Error{Status: resp.StatusCode, Err: fmt.Errorf("decode: %w", err)}
	}
	return false, nil
}

// sleep waits for d or until ctx is done.
func sleep(ctx context.Context, d time.Duration) error {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}
