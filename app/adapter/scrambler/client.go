// Package scrambler is the client for the Scrambler: the Cube Crafter API
// (https://api.cubecrafter.app/docs), which makes scrambles, draws them and
// solves them.
package scrambler

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"cubecrafter/app/domain/puzzle"
	"cubecrafter/app/usecase"
)

// Timeout is how long one request to the Scrambler may take. The slowest the
// bot sends, ten 4x4 scrambles, took up to 12 s when measured on 2026-12-25 with
// two others running: they share one CPU. A timeout isn't retried.
const Timeout = 30 * time.Second

const (
	// maxRetries is how many times a request is sent again after a 5xx or a
	// failed connection.
	maxRetries = 5
	// retryBackoff is the wait before the first retry. It doubles each time, so
	// the five waits add up to 15.5 s: whenever a new version of the Scrambler is
	// deployed, it is away while the old one finishes its requests and the new
	// one starts.
	retryBackoff = 500 * time.Millisecond
	// maxBodyBytes caps how much of a response is read. The largest picture is
	// about 64 KB.
	maxBodyBytes = 1 << 20
	// maxErrorBytes caps how much of a failed response's body an Error repeats.
	maxErrorBytes = 512
	// maxRunningMany is how many calls of Many run at once; the others wait.
	// Each can keep one of the Scrambler's eight threads busy for seconds, so
	// without a limit eight of them would block every other command.
	maxRunningMany = 2
)

// The widths, in pixels, that pictures are asked for in. The height follows
// from the puzzle's shape. A Square-1's picture is twice as high as it is wide,
// so it gets half the width.
const (
	pictureWidth        = 500
	square1PictureWidth = 250
)

// pngSignature is how every PNG file starts.
const pngSignature = "\x89PNG\r\n\x1a\n"

// ErrStopped is the cause of every call that Stop cut short or refused.
var ErrStopped = errors.New("scrambler: stopped for shutdown")

// Client calls the Scrambler. It satisfies usecase.ScrambleSource,
// usecase.TrainerSource, usecase.SolutionSource and usecase.SolutionChecker.
type Client struct {
	httpClient *http.Client
	baseURL    *url.URL
	backoff    time.Duration
	running    chan struct{}   // holds one value per running call of Many
	stopped    context.Context // done once Stop is called
	stop       context.CancelCauseFunc
}

var (
	_ usecase.ScrambleSource  = (*Client)(nil)
	_ usecase.TrainerSource   = (*Client)(nil)
	_ usecase.SolutionSource  = (*Client)(nil)
	_ usecase.SolutionChecker = (*Client)(nil)
)

// NewClient returns a client that sends its requests with httpClient to the
// Scrambler at baseURL, a scheme and a host with no path. The Scrambler needs
// no key. A nil httpClient uses one with Timeout.
func NewClient(httpClient *http.Client, baseURL *url.URL) *Client {
	if httpClient == nil {
		httpClient = &http.Client{Timeout: Timeout}
	}
	stopped, stop := context.WithCancelCause(context.Background())
	return &Client{
		httpClient: httpClient,
		baseURL:    baseURL,
		backoff:    retryBackoff,
		running:    make(chan struct{}, maxRunningMany),
		stopped:    stopped,
		stop:       stop,
	}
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
	Route  string // the call, such as "GET /v1/puzzles/333/scrambles?count=1"
	Status int    // the HTTP status, or 0 if there was no usable response
	Err    error

	detail string // why the Scrambler refused the request: a 400's "detail"
}

func (e *Error) Error() string { return "scrambler: " + e.Route + ": " + e.Err.Error() }

func (e *Error) Unwrap() []error { return []error{e.Err, usecase.ErrScramblerUnavailable} }

// scramblesResponse is the body of GET /v1/puzzles/{id}/scrambles.
type scramblesResponse struct {
	Scrambles []scrambleResponse `json:"scrambles"`
}

type scrambleResponse struct {
	Scramble string         `json:"scramble"`
	Images   imagesResponse `json:"images"`
}

// imagesResponse holds links to the scramble's picture, relative to the
// Scrambler's address.
type imagesResponse struct {
	PNG string `json:"png"`
}

// One returns a scramble of p with its picture. It takes two requests: one for
// the scramble, and one for the picture the answer links to.
func (c *Client) One(ctx context.Context, p puzzle.Puzzle) (usecase.Scramble, error) {
	scrambles, err := c.scrambles(ctx, p, 1)
	if err != nil {
		return usecase.Scramble{}, err
	}
	picture, err := c.picture(ctx, p, scrambles[0].Images.PNG)
	if err != nil {
		return usecase.Scramble{}, err
	}
	return usecase.Scramble{
		Text:  scrambles[0].Scramble,
		Image: base64.StdEncoding.EncodeToString(picture),
	}, nil
}

// Many returns n scrambles of p, without pictures. At most maxRunningMany calls
// run at once, whoever they are for. The others wait for their turn, which
// doesn't count towards a request's Timeout. A cancelled ctx ends the wait, and
// so does Stop: it ends the running calls, and refuses each waiting one as its
// turn comes. One never waits.
func (c *Client) Many(ctx context.Context, p puzzle.Puzzle, n int) ([]string, error) {
	select {
	case c.running <- struct{}{}:
		defer func() { <-c.running }()
	case <-ctx.Done():
		return nil, &Error{Route: "GET " + scramblesPath(p, n), Err: context.Cause(ctx)}
	}
	scrambles, err := c.scrambles(ctx, p, n)
	if err != nil {
		return nil, err
	}
	texts := make([]string, len(scrambles))
	for i, s := range scrambles {
		texts[i] = s.Scramble
	}
	return texts, nil
}

func scramblesPath(p puzzle.Puzzle, n int) string {
	return fmt.Sprintf("/v1/puzzles/%s/scrambles?count=%d", p.EventID(), n)
}

// scrambles asks for n scrambles of p. A response that doesn't hold exactly n,
// or holds a blank one, is a failure: the caller asked for n, and a message of
// blank lines can't be sent.
func (c *Client) scrambles(ctx context.Context, p puzzle.Puzzle, n int) ([]scrambleResponse, error) {
	path := scramblesPath(p, n)
	route := "GET " + path
	if p.EventID() == "" {
		return nil, &Error{Route: route, Err: fmt.Errorf("no event ID for %v", p)}
	}
	var r scramblesResponse
	err := c.get(ctx, route, path, func(body io.Reader) error {
		if err := json.UnmarshalRead(body, &r); err != nil {
			return fmt.Errorf("decode: %w", err)
		}
		if len(r.Scrambles) != n {
			return fmt.Errorf("response has %d scrambles, asked for %d", len(r.Scrambles), n)
		}
		if i := slices.IndexFunc(r.Scrambles, func(s scrambleResponse) bool { return strings.TrimSpace(s.Scramble) == "" }); i >= 0 {
			return fmt.Errorf("scramble %d of %d is blank", i+1, n)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return r.Scrambles, nil
}

// trainerResponse is the body of GET /v1/trainer/{set}/scrambles.
type trainerResponse struct {
	Scrambles []trainerScrambleResponse `json:"scrambles"`
}

type trainerScrambleResponse struct {
	Case     trainerCaseResponse `json:"case"`
	Scramble string              `json:"scramble"`
	Images   imagesResponse      `json:"images"`
}

type trainerCaseResponse struct {
	ID string `json:"id"`
}

// Case returns a scramble that leads to the case of set with this ID, or to a
// random one if caseID is empty, with its picture. Like One it takes two
// requests, and never waits for its turn.
//
// Anything but one scramble, for the case asked for, is a failure: the user
// would practice something else than they chose.
func (c *Client) Case(ctx context.Context, set, caseID string) (usecase.TrainerCase, error) {
	path := "/v1/trainer/" + url.PathEscape(set) + "/scrambles?count=1"
	if caseID != "" {
		path += "&case=" + url.QueryEscape(caseID)
	}
	route := "GET " + path
	var r trainerResponse
	err := c.get(ctx, route, path, func(body io.Reader) error {
		if err := json.UnmarshalRead(body, &r); err != nil {
			return fmt.Errorf("decode: %w", err)
		}
		if len(r.Scrambles) != 1 {
			return fmt.Errorf("response has %d scrambles, asked for 1", len(r.Scrambles))
		}
		s := r.Scrambles[0]
		switch {
		case strings.TrimSpace(s.Scramble) == "":
			return errors.New("the scramble is blank")
		case s.Case.ID == "":
			return errors.New("the scramble doesn't say which case it is for")
		case caseID != "" && !strings.EqualFold(s.Case.ID, caseID):
			return fmt.Errorf("the scramble is for case %q, asked for %q", s.Case.ID, caseID)
		}
		return nil
	})
	if err != nil {
		return usecase.TrainerCase{}, err
	}
	s := r.Scrambles[0]
	picture, err := c.picture(ctx, puzzle.Cube3, s.Images.PNG)
	if err != nil {
		return usecase.TrainerCase{}, err
	}
	return usecase.TrainerCase{
		ID: s.Case.ID,
		Scramble: usecase.Scramble{
			Text:  s.Scramble,
			Image: base64.StdEncoding.EncodeToString(picture),
		},
	}, nil
}

// picture returns the PNG of a scramble of p, from the link the Scrambler gave
// for it. The link is used as it is, with the width added: it holds the whole
// scramble, whose "++" and line breaks (megaminx) are already escaped.
//
// Anything but a PNG is a failure. The daily challenge stores its picture, so a
// bad one would be shown all day.
func (c *Client) picture(ctx context.Context, p puzzle.Puzzle, link string) ([]byte, error) {
	route := "GET /v1/puzzles/" + p.EventID() + "/image.png"
	if link == "" {
		return nil, &Error{Route: route, Err: errors.New("the scramble has no link to its picture")}
	}
	width := pictureWidth
	if p == puzzle.Square1 {
		width = square1PictureWidth
	}
	var png []byte
	err := c.get(ctx, route, fmt.Sprintf("%s&width=%d", link, width), func(body io.Reader) error {
		var err error
		if png, err = io.ReadAll(body); err != nil {
			return fmt.Errorf("read: %w", err)
		}
		if !bytes.HasPrefix(png, []byte(pngSignature)) {
			return errors.New("the picture is not a PNG")
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return png, nil
}

// solutionResponse is the body of GET /v1/puzzles/{id}/solution. An empty
// Solution is an answer, nothing to solve; nil means there was none.
type solutionResponse struct {
	Solution *string `json:"solution"`
}

// Solution returns moves that solve a scramble of p, or "" for one that leaves
// p solved already. A scramble the Scrambler refuses is a *usecase.MovesError.
func (c *Client) Solution(ctx context.Context, p puzzle.Puzzle, scramble string) (string, error) {
	path := "/v1/puzzles/" + p.EventID() + "/solution"
	route := "GET " + path
	if p.EventID() == "" {
		return "", &Error{Route: route, Err: fmt.Errorf("no event ID for %v", p)}
	}
	query := url.Values{"scramble": {scramble}}
	var r solutionResponse
	err := c.getMoves(ctx, route, path+"?"+query.Encode(), func(body io.Reader) error {
		if err := json.UnmarshalRead(body, &r); err != nil {
			return fmt.Errorf("decode: %w", err)
		}
		if r.Solution == nil {
			return errors.New("the response has no solution")
		}
		return nil
	})
	if err != nil {
		return "", err
	}
	return *r.Solution, nil
}

// checkResponse is the body of GET /v1/puzzles/{id}/check. Solved is nil when
// the answer doesn't hold it.
type checkResponse struct {
	Solved *bool `json:"solved"`
}

// Check reports whether solution, done after scramble, leaves p solved, however
// it is then held. Moves the Scrambler refuses are a *usecase.MovesError.
//
// An answer that doesn't say whether it is solved is a failure: "not solved"
// would tell the user that a right solution is wrong.
func (c *Client) Check(ctx context.Context, p puzzle.Puzzle, scramble, solution string) (bool, error) {
	path := "/v1/puzzles/" + p.EventID() + "/check"
	route := "GET " + path
	if p.EventID() == "" {
		return false, &Error{Route: route, Err: fmt.Errorf("no event ID for %v", p)}
	}
	// Encode escapes a megaminx's "++", which would otherwise mean two spaces.
	query := url.Values{"scramble": {scramble}, "solution": {solution}}
	var r checkResponse
	err := c.getMoves(ctx, route, path+"?"+query.Encode(), func(body io.Reader) error {
		if err := json.UnmarshalRead(body, &r); err != nil {
			return fmt.Errorf("decode: %w", err)
		}
		if r.Solved == nil {
			return errors.New("the answer doesn't say whether it is solved")
		}
		return nil
	})
	if err != nil {
		return false, err
	}
	return *r.Solved, nil
}

// problemResponse is the body of a refusal (RFC 9457, application/problem+json).
type problemResponse struct {
	Detail string `json:"detail"`
}

// getMoves is get for a request that holds moves a user gave. When the
// Scrambler refuses them, a 400 that says why, the error is a
// *usecase.MovesError instead of an *Error. A 400 that doesn't say why stays an
// *Error: it is the request that was wrong, not the moves.
//
// route goes in the log, so it leaves the moves out.
func (c *Client) getMoves(ctx context.Context, route, ref string, decode func(io.Reader) error) error {
	err := c.get(ctx, route, ref, decode)
	if e, ok := errors.AsType[*Error](err); ok && e.detail != "" {
		return &usecase.MovesError{Detail: e.detail}
	}
	return err
}

// get sends GET ref, a path with its query, and hands a 200 response's body to
// decode. It sends the request again after a 5xx or a failed connection, up to
// maxRetries times, waiting longer each time. Stop ends it at any point.
func (c *Client) get(ctx context.Context, route, ref string, decode func(io.Reader) error) error {
	if c.stopped.Err() != nil {
		return &Error{Route: route, Err: context.Cause(c.stopped)}
	}
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	unwatch := context.AfterFunc(c.stopped, func() { cancel(context.Cause(c.stopped)) })
	defer unwatch()

	u, err := c.baseURL.Parse(ref)
	if err != nil {
		return &Error{Route: route, Err: err}
	}
	var last *Error
	for attempt := range maxRetries + 1 {
		if attempt > 0 {
			if sleep(ctx, c.backoff<<(attempt-1)) != nil {
				return &Error{Route: route, Status: last.Status, Err: context.Cause(ctx)}
			}
		}
		retry, err := c.try(ctx, u.String(), decode)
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
func (c *Client) try(ctx context.Context, u string, decode func(io.Reader) error) (retry bool, _ *Error) {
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
		body, _ := io.ReadAll(io.LimitReader(resp.Body, maxBodyBytes))
		e := &Error{
			Status: resp.StatusCode,
			Err:    fmt.Errorf("%s: %s", resp.Status, body[:min(len(body), maxErrorBytes)]),
		}
		if resp.StatusCode == http.StatusBadRequest {
			var problem problemResponse
			if json.Unmarshal(body, &problem) == nil {
				e.detail = strings.TrimSpace(problem.Detail)
			}
		}
		return resp.StatusCode >= 500, e
	}
	if err := decode(io.LimitReader(resp.Body, maxBodyBytes)); err != nil {
		return false, &Error{Status: resp.StatusCode, Err: err}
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
