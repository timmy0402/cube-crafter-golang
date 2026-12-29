// Package botlist posts the bot's server count and its commands to
// DiscordBotList (discordbotlist.com).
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

	"cubecrafter/app/adapter/discord"
)

// baseURL is DiscordBotList's API.
const baseURL = "https://discordbotlist.com/api/v1"

// The routes, as errors name them.
const (
	statsRoute    = "POST /api/v1/bots/{id}/stats"
	commandsRoute = "POST /api/v1/bots/{id}/commands"
)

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
	return c.post(ctx, statsRoute, "/stats", c.token, statsRequest{Guilds: guilds})
}

// PostCommands sends the bot's commands to DiscordBotList, which shows them on
// the bot's page. The body is the list Discord gets when the commands are
// registered. Its errors never include the token.
func (c *Client) PostCommands(ctx context.Context, cmds []discord.ApplicationCommandRequest) error {
	// This route's docs ask for "Bot <token>"; the server count's ask for the
	// token alone.
	return c.post(ctx, commandsRoute, "/commands", "Bot "+c.token, cmds)
}

// post sends body as JSON to path under the bot's own URL, with auth as the
// Authorization header. Errors name route.
func (c *Client) post(ctx context.Context, route, path, auth string, body any) error {
	b, err := json.Marshal(body)
	if err != nil {
		return fmt.Errorf("botlist: %s: %w", route, err)
	}
	u := c.baseURL + "/bots/" + strconv.FormatInt(c.appID, 10) + path
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u, bytes.NewReader(b))
	if err != nil {
		return fmt.Errorf("botlist: %s: %w", route, err)
	}
	req.Header.Set("Authorization", auth)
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
