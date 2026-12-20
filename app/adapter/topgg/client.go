// Package topgg posts the bot's server count to Top.gg, through its v1 API.
package topgg

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json/v2"
	"fmt"
	"io"
	"net/http"
)

// metricsURL is where a project token posts its own project's metrics:
// "@me" stands for the project the token belongs to.
const metricsURL = "https://top.gg/api/v1/projects/@me/metrics"

// route names the call in errors.
const route = "PATCH /api/v1/projects/@me/metrics"

// Client posts to Top.gg with a v1 project token. Create it with NewClient.
type Client struct {
	httpClient *http.Client
	token      string
	url        string
}

// NewClient returns a client that authenticates with token, a Top.gg v1
// project token (a legacy v0 token is refused by v1). A nil httpClient uses
// http.DefaultClient.
func NewClient(httpClient *http.Client, token string) *Client {
	return &Client{httpClient: cmp.Or(httpClient, http.DefaultClient), token: token, url: metricsURL}
}

// metricsRequest is the body of PATCH /projects/@me/metrics for a Discord bot.
type metricsRequest struct {
	ServerCount int `json:"server_count"`
}

// PostStats sets the bot's server count on Top.gg. Top.gg answers 204. Its
// errors never include the token.
func (c *Client) PostStats(ctx context.Context, guilds int) error {
	body, err := json.Marshal(metricsRequest{ServerCount: guilds})
	if err != nil {
		return fmt.Errorf("topgg: %s: %w", route, err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPatch, c.url, bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("topgg: %s: %w", route, err)
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("topgg: %s: %w", route, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<10))
		return fmt.Errorf("topgg: %s: %s: %s", route, resp.Status, msg)
	}
	return nil
}
