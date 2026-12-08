package discord

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json/v2"
	"io"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"cubecrafter/app/adapter/discord/gateway"
)

// apiURL uses the same API version as the gateway.
const apiURL = "https://discord.com/api/v" + gateway.APIVersion

// userAgent is the User-Agent Discord requires from bots:
// DiscordBot ($url, $versionNumber).
const userAgent = "DiscordBot (https://github.com/timmy0402/cube-crafter-golang, 0.1.0)"

const (
	// maxRetries is how many times one request is sent again after a 429.
	maxRetries = 3
	// fallbackRetryAfter is the wait after a 429 that gives no retry time.
	fallbackRetryAfter = time.Second
)

// Client makes raw calls to the Discord REST API. Create it with NewClient.
type Client struct {
	HTTPClient *http.Client
	token      string
}

// NewClient returns a REST client that authenticates as the bot. A nil
// httpClient uses http.DefaultClient.
func NewClient(httpClient *http.Client, token string) *Client {
	return &Client{
		HTTPClient: cmp.Or(httpClient, http.DefaultClient),
		token:      token,
	}
}

// Do sends req with the bot's Authorization and User-Agent headers. On a 429
// it waits as long as Discord says and sends the request again, up to
// maxRetries times, after which the 429 response is returned. A request with a
// body is only sent again if req.GetBody can recreate it, which
// http.NewRequest arranges for in-memory bodies.
func (c *Client) Do(req *http.Request) (*http.Response, error) {
	req.Header.Set("Authorization", "Bot "+c.token)
	req.Header.Set("User-Agent", userAgent)
	for attempt := 0; ; attempt++ {
		resp, err := c.HTTPClient.Do(req)
		if err != nil || resp.StatusCode != http.StatusTooManyRequests || attempt == maxRetries {
			return resp, err
		}
		next, ok := resendable(req)
		if !ok {
			return resp, nil
		}
		wait := retryAfter(resp)
		// Close before sleeping, so a wait cut short by ctx doesn't leave the
		// body open.
		if err := resp.Body.Close(); err != nil {
			return nil, err
		}
		if err := sleep(req.Context(), wait); err != nil {
			return nil, err
		}
		req = next
	}
}

// resendable returns a copy of req that can be sent again, with a fresh body.
func resendable(req *http.Request) (*http.Request, bool) {
	next := req.Clone(req.Context())
	if req.Body == nil || req.Body == http.NoBody {
		return next, true
	}
	if req.GetBody == nil {
		return nil, false
	}
	body, err := req.GetBody()
	if err != nil {
		return nil, false
	}
	next.Body = body
	return next, true
}

// retryAfter reads how long a 429 response says to wait: retry_after from the
// JSON body, or the Retry-After header for a 429 from Cloudflare, which has no
// JSON body. It consumes the body.
func retryAfter(resp *http.Response) time.Duration {
	var body struct {
		RetryAfter float64 `json:"retry_after"`
	}
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<10))
	if json.Unmarshal(data, &body) == nil && body.RetryAfter > 0 {
		return time.Duration(body.RetryAfter * float64(time.Second))
	}
	if after, ok := parseSeconds(resp.Header.Get("Retry-After")); ok {
		return after
	}
	return fallbackRetryAfter
}

// parseSeconds parses a number of seconds, which may have a fraction.
func parseSeconds(s string) (time.Duration, bool) {
	f, err := strconv.ParseFloat(s, 64)
	if err != nil || !(f >= 0) || math.IsInf(f, 1) {
		return 0, false
	}
	return time.Duration(f * float64(time.Second)), true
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

func (c *Client) GetGatewayBot(ctx context.Context) (*http.Response, error) {
	url := apiURL + "/gateway/bot"
	req, err := http.NewRequestWithContext(ctx, "GET", url, nil)
	if err != nil {
		return nil, err
	}
	return c.Do(req)
}

// CreateInteractionResponse answers an interaction:
// POST /interactions/{id}/{token}/callback. Discord returns 204.
func (c *Client) CreateInteractionResponse(ctx context.Context, interactionID int64, token string, body InteractionCallbackRequest) (*http.Response, error) {
	u := apiURL + "/interactions/" + strconv.FormatInt(interactionID, 10) + "/" + url.PathEscape(token) + "/callback"
	req, err := newJSONRequest(ctx, http.MethodPost, u, body)
	if err != nil {
		return nil, err
	}
	return c.Do(req)
}

// BulkOverwriteGlobalCommands replaces every global command of the
// application: PUT /applications/{app}/commands. Discord returns 200 with the
// commands.
func (c *Client) BulkOverwriteGlobalCommands(ctx context.Context, appID int64, cmds []ApplicationCommandRequest) (*http.Response, error) {
	u := apiURL + "/applications/" + strconv.FormatInt(appID, 10) + "/commands"
	req, err := newJSONRequest(ctx, http.MethodPut, u, cmds)
	if err != nil {
		return nil, err
	}
	return c.Do(req)
}

// BulkOverwriteGuildCommands replaces every command the application has in one
// guild: PUT /applications/{app}/guilds/{guild}/commands. Discord returns 200
// with the commands.
func (c *Client) BulkOverwriteGuildCommands(ctx context.Context, appID, guildID int64, cmds []ApplicationCommandRequest) (*http.Response, error) {
	u := apiURL + "/applications/" + strconv.FormatInt(appID, 10) + "/guilds/" + strconv.FormatInt(guildID, 10) + "/commands"
	req, err := newJSONRequest(ctx, http.MethodPut, u, cmds)
	if err != nil {
		return nil, err
	}
	return c.Do(req)
}

// newJSONRequest returns a request with body encoded as JSON. The body is an
// in-memory reader, so Do can send it again after a 429.
func newJSONRequest(ctx context.Context, method, u string, body any) (*http.Request, error) {
	data, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, method, u, bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	return req, nil
}
