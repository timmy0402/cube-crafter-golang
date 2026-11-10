package discord

import (
	"context"
	"encoding/json/v2"
	"fmt"
	"io"
	"net/http"
	"time"

	"cubecrafter/app/adapter/discord/gateway"
)

// Service wraps the raw API calls on Client: it checks each response's status,
// decodes the body and converts it to the types the rest of the bot uses.
type Service struct {
	client *Client
}

func NewService(client *Client) *Service {
	return &Service{client: client}
}

// gatewayBotResponse is the body of GET /gateway/bot.
type gatewayBotResponse struct {
	URL               string `json:"url"`
	Shards            int    `json:"shards"`
	SessionStartLimit struct {
		Total          int   `json:"total"`
		Remaining      int   `json:"remaining"`
		ResetAfter     int64 `json:"reset_after"` // milliseconds
		MaxConcurrency int   `json:"max_concurrency"`
	} `json:"session_start_limit"`
}

// GatewayBot fetches the gateway URL, the recommended shard count and the
// session start limit. It satisfies gateway.BotInfoSource.
func (s *Service) GatewayBot(ctx context.Context) (gateway.BotInfo, error) {
	resp, err := s.client.GetGatewayBot(ctx)
	if err != nil {
		return gateway.BotInfo{}, fmt.Errorf("discord: GET /gateway/bot: %w", err)
	}
	defer resp.Body.Close()
	if err := checkStatus(resp); err != nil {
		return gateway.BotInfo{}, err
	}

	var r gatewayBotResponse
	if err := json.UnmarshalRead(resp.Body, &r); err != nil {
		return gateway.BotInfo{}, fmt.Errorf("discord: decode GET /gateway/bot: %w", err)
	}
	return gateway.BotInfo{
		URL:    r.URL,
		Shards: r.Shards,
		SessionStartLimit: gateway.SessionStartLimit{
			Total:          r.SessionStartLimit.Total,
			Remaining:      r.SessionStartLimit.Remaining,
			ResetAfter:     time.Duration(r.SessionStartLimit.ResetAfter) * time.Millisecond,
			MaxConcurrency: r.SessionStartLimit.MaxConcurrency,
		},
	}, nil
}

// checkStatus returns an error for a non-2xx response, including the start of
// its body, which is where Discord explains what went wrong.
func checkStatus(resp *http.Response) error {
	if resp.StatusCode >= 200 && resp.StatusCode <= 299 {
		return nil
	}
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<10))
	return fmt.Errorf("discord: %s %s: %s: %s", resp.Request.Method, resp.Request.URL.Path, resp.Status, body)
}
