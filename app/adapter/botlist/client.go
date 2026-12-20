// Package botlist posts the bot's server count to DiscordBotList
// (discordbotlist.com).
package botlist

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json/v2"
	"fmt"
	"io"
	"net/http"
	"strconv"
)

// baseURL is DiscordBotList's API.
const baseURL = "https://discordbotlist.com/api/v1"

// route names the call in errors.
const route = "POST /api/v1/bots/{id}/stats"

// Client posts to DiscordBotList. Create it with NewClient.
type Client struct {
	httpClient *http.Client
	appID      int64
	token      string
	baseURL    string
}

// NewClient returns a client that posts for the bot with this application ID,
// authenticating with its DiscordBotList token. A nil httpClient uses
// http.DefaultClient.
func NewClient(httpClient *http.Client, appID int64, token string) *Client {
	return &Client{httpClient: cmp.Or(httpClient, http.DefaultClient), appID: appID, token: token, baseURL: baseURL}
}

// statsRequest is the body of POST /bots/{id}/stats.
type statsRequest struct {
	Guilds int `json:"guilds"`
}

// PostStats sets the bot's server count on DiscordBotList. Its errors never
// include the token.
func (c *Client) PostStats(ctx context.Context, guilds int) error {
	body, err := json.Marshal(statsRequest{Guilds: guilds})
	if err != nil {
		return fmt.Errorf("botlist: %s: %w", route, err)
	}
	u := c.baseURL + "/bots/" + strconv.FormatInt(c.appID, 10) + "/stats"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u, bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("botlist: %s: %w", route, err)
	}
	req.Header.Set("Authorization", c.token)
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("botlist: %s: %w", route, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<10))
		return fmt.Errorf("botlist: %s: %s: %s", route, resp.Status, msg)
	}
	return nil
}
