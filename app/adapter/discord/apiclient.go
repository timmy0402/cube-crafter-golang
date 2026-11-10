package discord

import (
	"cmp"
	"context"
	"net/http"

	"cubecrafter/app/adapter/discord/gateway"
)

// apiURL uses the same API version as the gateway.
const apiURL = "https://discord.com/api/v" + gateway.APIVersion

// userAgent is the User-Agent Discord requires from bots:
// DiscordBot ($url, $versionNumber).
const userAgent = "DiscordBot (https://github.com/timmy0402/cube-crafter-golang, 0.1.0)"

// Client makes raw calls to the Discord REST API. Create it with NewClient.
type Client struct {
	HTTPClient *http.Client
	token      string
	limits     *rateLimiter
}

// NewClient returns a REST client that authenticates as the bot. A nil
// httpClient uses http.DefaultClient.
func NewClient(httpClient *http.Client, token string) *Client {
	return &Client{
		HTTPClient: cmp.Or(httpClient, http.DefaultClient),
		token:      token,
		limits:     newRateLimiter(),
	}
}

// Do sends req with the bot's Authorization and User-Agent headers, within
// Discord's rate limits. A 429 is waited out and the request sent again, up
// to maxRetries times, after which the 429 response is returned. A request
// with a body is only sent again if req.GetBody can recreate it, which
// http.NewRequest arranges for in-memory bodies.
func (c *Client) Do(req *http.Request) (*http.Response, error) {
	req.Header.Set("Authorization", "Bot "+c.token)
	req.Header.Set("User-Agent", userAgent)
	r := parseRoute(req.Method, req.URL.Path)
	for attempt := 0; ; attempt++ {
		b, err := c.limits.acquire(req.Context(), r)
		if err != nil {
			return nil, err
		}
		resp, err := c.HTTPClient.Do(req)
		if err == nil {
			c.limits.update(r, b, resp)
		}
		c.limits.release(b)
		if err != nil || resp.StatusCode != http.StatusTooManyRequests || attempt == maxRetries {
			return resp, err
		}
		next, ok := resendable(req)
		if !ok {
			return resp, nil
		}
		resp.Body.Close()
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

func (c *Client) GetGatewayBot(ctx context.Context) (*http.Response, error) {
	url := apiURL + "/gateway/bot"
	req, err := http.NewRequestWithContext(ctx, "GET", url, nil)
	if err != nil {
		return nil, err
	}
	return c.Do(req)
}
