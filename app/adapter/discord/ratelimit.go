package discord

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json/v2"
	"io"
	"maps"
	"math"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"cubecrafter/app/adapter/discord/gateway"
)

const (
	// maxRetries is how many times one request is sent again after a 429.
	maxRetries = 3
	// fallbackRetryAfter is the wait after a 429 that gives no retry time.
	fallbackRetryAfter = time.Second
	// sweepEvery is how often idle buckets are dropped. Interaction tokens
	// make a new bucket per interaction, which would otherwise pile up.
	sweepEvery = time.Minute
)

// route identifies a request for rate limiting.
type route struct {
	// key is the method and path with IDs and tokens replaced, such as
	// "PATCH /webhooks/:id/:token/messages/@original".
	key string
	// major is the top-level resource Discord limits on its own: a channel
	// or guild ID, a webhook ID and token, or an interaction ID.
	major string
	// interaction marks an interaction endpoint, which the global limit
	// does not cover.
	interaction bool
}

// parseRoute returns the route of a request to the Discord API.
func parseRoute(method, path string) route {
	path, _ = strings.CutPrefix(path, "/api/v"+gateway.APIVersion)
	parts := strings.Split(strings.Trim(path, "/"), "/")
	var r route
	if len(parts) >= 2 && isID(parts[1]) {
		switch parts[0] {
		case "channels", "guilds":
			r.major = parts[1]
		case "webhooks":
			r.major = parts[1]
			if len(parts) >= 3 {
				// Interaction responses are webhook calls made with the
				// application ID and the interaction token.
				r.major += "/" + parts[2]
				parts[2] = ":token"
				r.interaction = true
			}
		case "interactions":
			// Each interaction is answered once, so it never waits on another.
			r.major = parts[1]
			if len(parts) >= 3 {
				parts[2] = ":token"
			}
			r.interaction = true
		}
	}
	for i, p := range parts {
		if isID(p) {
			parts[i] = ":id"
		}
	}
	r.key = method + " /" + strings.Join(parts, "/")
	return r
}

// isID reports whether s is a snowflake.
func isID(s string) bool {
	return s != "" && strings.Trim(s, "0123456789") == ""
}

// rateLimiter keeps a Client within Discord's REST rate limits. It learns each
// bucket from the X-RateLimit-* headers and sends one request at a time per
// bucket, so a response's headers are applied before the next request goes
// out. It waits while a bucket is used up, and after a global 429 it holds
// back every request except those to interaction endpoints.
type rateLimiter struct {
	mu        sync.Mutex
	hashes    map[string]string  // route key -> X-RateLimit-Bucket
	buckets   map[string]*bucket // bucketKey -> bucket
	global    time.Time          // after a global 429, no request before this
	lastSweep time.Time
}

// bucket is one rate limit, as the latest response reported it.
type bucket struct {
	turn      chan struct{} // full while a request in this bucket is in flight
	users     int           // requests holding or waiting for the turn
	remaining int           // -1 until a response reports it
	resetAt   time.Time
}

func newRateLimiter() *rateLimiter {
	return &rateLimiter{hashes: make(map[string]string), buckets: make(map[string]*bucket)}
}

// bucketKey is where a route's limit is kept: its bucket hash once Discord
// has reported one, otherwise the route itself, plus the major parameter.
// The caller holds l.mu.
func (l *rateLimiter) bucketKey(r route) string {
	return cmp.Or(l.hashes[r.key], r.key) + " " + r.major
}

// acquire waits until a request on r may be sent and returns its bucket. The
// caller must call release once the response has been passed to update.
func (l *rateLimiter) acquire(ctx context.Context, r route) (*bucket, error) {
	l.mu.Lock()
	key := l.bucketKey(r)
	b := l.buckets[key]
	if b == nil {
		b = &bucket{turn: make(chan struct{}, 1), remaining: -1}
		l.buckets[key] = b
	}
	b.users++
	l.mu.Unlock()

	select {
	case b.turn <- struct{}{}:
	case <-ctx.Done():
		l.leave(b)
		return nil, ctx.Err()
	}
	for {
		l.mu.Lock()
		now := time.Now()
		var until time.Time
		switch {
		case !r.interaction && now.Before(l.global):
			until = l.global
		case b.remaining == 0 && now.Before(b.resetAt):
			until = b.resetAt
		}
		l.mu.Unlock()
		if until.IsZero() {
			return b, nil
		}
		if err := sleepUntil(ctx, until); err != nil {
			l.release(b)
			return nil, err
		}
	}
}

// release ends a request's turn in its bucket.
func (l *rateLimiter) release(b *bucket) {
	<-b.turn
	l.leave(b)
}

func (l *rateLimiter) leave(b *bucket) {
	l.mu.Lock()
	b.users--
	l.mu.Unlock()
}

// update records the rate limit state that resp reports for a request on r.
func (l *rateLimiter) update(r route, b *bucket, resp *http.Response) {
	var wait time.Duration
	var global bool
	if resp.StatusCode == http.StatusTooManyRequests {
		wait, global = parse429(resp)
	}
	h := resp.Header
	now := time.Now()

	l.mu.Lock()
	defer l.mu.Unlock()
	if hash := h.Get("X-RateLimit-Bucket"); hash != "" && l.hashes[r.key] != hash {
		// From now on the route's requests find the bucket by its hash,
		// which every route Discord limits together shares.
		l.hashes[r.key] = hash
		key := l.bucketKey(r)
		if shared := l.buckets[key]; shared != nil {
			b = shared
		} else {
			l.buckets[key] = b
		}
	}
	if remaining, err := strconv.Atoi(h.Get("X-RateLimit-Remaining")); err == nil {
		if after, ok := parseSeconds(h.Get("X-RateLimit-Reset-After")); ok {
			b.remaining, b.resetAt = remaining, now.Add(after)
		}
	}
	if wait > 0 {
		until := now.Add(wait)
		b.remaining = 0
		if until.After(b.resetAt) {
			b.resetAt = until
		}
		if global && until.After(l.global) {
			l.global = until
		}
	}
	l.sweep(now)
}

// sweep drops buckets that no request is using and that no longer limit
// anything. The caller holds l.mu.
func (l *rateLimiter) sweep(now time.Time) {
	if now.Sub(l.lastSweep) < sweepEvery {
		return
	}
	l.lastSweep = now
	maps.DeleteFunc(l.buckets, func(_ string, b *bucket) bool {
		return b.users == 0 && now.After(b.resetAt)
	})
}

// parse429 reads how long a 429 response says to wait and whether it hit the
// global limit. The body stays readable for the caller.
func parse429(resp *http.Response) (wait time.Duration, global bool) {
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<10))
	resp.Body.Close()
	resp.Body = io.NopCloser(bytes.NewReader(data))

	var body struct {
		RetryAfter float64 `json:"retry_after"`
		Global     bool    `json:"global"`
	}
	_ = json.Unmarshal(data, &body)
	h := resp.Header
	global = body.Global || h.Get("X-RateLimit-Global") == "true" || h.Get("X-RateLimit-Scope") == "global"

	if body.RetryAfter > 0 {
		return time.Duration(body.RetryAfter * float64(time.Second)), global
	}
	// A 429 from Cloudflare has no JSON body, only the header.
	if after, ok := parseSeconds(h.Get("Retry-After")); ok {
		return after, global
	}
	return fallbackRetryAfter, global
}

// parseSeconds parses a number of seconds, which may have a fraction.
func parseSeconds(s string) (time.Duration, bool) {
	f, err := strconv.ParseFloat(s, 64)
	if err != nil || !(f >= 0) || math.IsInf(f, 1) {
		return 0, false
	}
	return time.Duration(f * float64(time.Second)), true
}

// sleepUntil waits until t or until ctx is done.
func sleepUntil(ctx context.Context, t time.Time) error {
	timer := time.NewTimer(time.Until(t))
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}
