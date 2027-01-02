package discord

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json/v2"
	"io"
	"math"
	"mime"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"net/url"
	"path"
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
// maxRetries times, after which the 429 response is returned. A wait that
// would outlast req's deadline isn't started: the 429 is returned at once, so
// the caller learns it was rate limited, not that it timed out. A returned 429
// keeps its body readable. A request with a body is only sent again if
// req.GetBody can recreate it, which http.NewRequest arranges for in-memory
// bodies.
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
		// The body says how long to wait, and stays readable in case the 429
		// is returned. Closed before sleeping, so a wait cut short by ctx
		// doesn't leave the connection's body open.
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<10))
		if err := resp.Body.Close(); err != nil {
			return nil, err
		}
		resp.Body = io.NopCloser(bytes.NewReader(body))
		wait := retryAfter(body, resp.Header)
		if deadline, ok := req.Context().Deadline(); ok && time.Until(deadline) < wait {
			return resp, nil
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

// retryAfter reads how long a 429 says to wait: retry_after from its JSON
// body, or the Retry-After header for a 429 from Cloudflare, which has no JSON
// body.
func retryAfter(body []byte, header http.Header) time.Duration {
	var b struct {
		RetryAfter float64 `json:"retry_after"`
	}
	if json.Unmarshal(body, &b) == nil && b.RetryAfter > 0 {
		return time.Duration(b.RetryAfter * float64(time.Second))
	}
	if after, ok := parseSeconds(header.Get("Retry-After")); ok {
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
// POST /interactions/{id}/{token}/callback. Discord returns 204. A message
// with Files is sent as a multipart body.
func (c *Client) CreateInteractionResponse(ctx context.Context, interactionID int64, token string, body InteractionCallbackRequest) (*http.Response, error) {
	u := apiURL + "/interactions/" + strconv.FormatInt(interactionID, 10) + "/" + url.PathEscape(token) + "/callback"
	var files []File
	if body.Data != nil && len(body.Data.Files) > 0 {
		data := withAttachments(*body.Data)
		body.Data, files = &data, data.Files
	}
	req, err := newMessageRequest(ctx, http.MethodPost, u, body, files)
	if err != nil {
		return nil, err
	}
	return c.Do(req)
}

// EditOriginalInteractionResponse replaces the reply to an interaction, such
// as the "thinking…" a deferral shows:
// PATCH /webhooks/{app}/{token}/messages/@original. Discord returns 200 with
// the message. A message with Files is sent as a multipart body.
func (c *Client) EditOriginalInteractionResponse(ctx context.Context, appID int64, token string, body MessageRequest) (*http.Response, error) {
	u := apiURL + "/webhooks/" + strconv.FormatInt(appID, 10) + "/" + url.PathEscape(token) + "/messages/@original"
	body = withAttachments(body)
	req, err := newMessageRequest(ctx, http.MethodPatch, u, body, body.Files)
	if err != nil {
		return nil, err
	}
	return c.Do(req)
}

// CreateFollowupMessage sends another message for an interaction after its
// reply: POST /webhooks/{app}/{token}. Discord returns 200 with the message.
// A message with Files is sent as a multipart body.
func (c *Client) CreateFollowupMessage(ctx context.Context, appID int64, token string, body MessageRequest) (*http.Response, error) {
	u := apiURL + "/webhooks/" + strconv.FormatInt(appID, 10) + "/" + url.PathEscape(token)
	body = withAttachments(body)
	req, err := newMessageRequest(ctx, http.MethodPost, u, body, body.Files)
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

// ListGuildMembers lists up to limit (1–1000) members of a guild, those whose
// user ID is above after: GET /guilds/{guild}/members. Discord returns 200
// with the members. It needs the Server Members intent enabled on the
// application.
func (c *Client) ListGuildMembers(ctx context.Context, guildID, after int64, limit int) (*http.Response, error) {
	q := url.Values{}
	q.Set("limit", strconv.Itoa(limit))
	q.Set("after", strconv.FormatInt(after, 10))
	u := apiURL + "/guilds/" + strconv.FormatInt(guildID, 10) + "/members?" + q.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	return c.Do(req)
}

// GetGuild fetches a guild the bot is in: GET /guilds/{guild}. Discord returns
// 200 with the guild.
func (c *Client) GetGuild(ctx context.Context, guildID int64) (*http.Response, error) {
	u := apiURL + "/guilds/" + strconv.FormatInt(guildID, 10)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	return c.Do(req)
}

// GetGuildMember fetches one member of a guild, with their roles:
// GET /guilds/{guild}/members/{user}. Discord returns 200 with the member.
func (c *Client) GetGuildMember(ctx context.Context, guildID, userID int64) (*http.Response, error) {
	u := apiURL + "/guilds/" + strconv.FormatInt(guildID, 10) + "/members/" + strconv.FormatInt(userID, 10)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	return c.Do(req)
}

// AddGuildMemberRole gives a member a role:
// PUT /guilds/{guild}/members/{user}/roles/{role}. Discord returns 204. It
// needs the Manage Roles permission, and a role below the bot's highest.
func (c *Client) AddGuildMemberRole(ctx context.Context, guildID, userID, roleID int64) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPut, memberRoleURL(guildID, userID, roleID), nil)
	if err != nil {
		return nil, err
	}
	return c.Do(req)
}

// RemoveGuildMemberRole takes a role from a member:
// DELETE /guilds/{guild}/members/{user}/roles/{role}. Discord returns 204. It
// needs the same as AddGuildMemberRole.
func (c *Client) RemoveGuildMemberRole(ctx context.Context, guildID, userID, roleID int64) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodDelete, memberRoleURL(guildID, userID, roleID), nil)
	if err != nil {
		return nil, err
	}
	return c.Do(req)
}

func memberRoleURL(guildID, userID, roleID int64) string {
	return apiURL + "/guilds/" + strconv.FormatInt(guildID, 10) + "/members/" + strconv.FormatInt(userID, 10) +
		"/roles/" + strconv.FormatInt(roleID, 10)
}

// ListGuildRoles lists a guild's roles: GET /guilds/{guild}/roles. Discord
// returns 200 with the roles.
func (c *Client) ListGuildRoles(ctx context.Context, guildID int64) (*http.Response, error) {
	u := apiURL + "/guilds/" + strconv.FormatInt(guildID, 10) + "/roles"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	return c.Do(req)
}

// CreateGuildRole creates a role in a guild: POST /guilds/{guild}/roles.
// Discord returns the role. It needs the Manage Roles permission.
func (c *Client) CreateGuildRole(ctx context.Context, guildID int64, body createRoleRequest) (*http.Response, error) {
	u := apiURL + "/guilds/" + strconv.FormatInt(guildID, 10) + "/roles"
	req, err := newJSONRequest(ctx, http.MethodPost, u, body)
	if err != nil {
		return nil, err
	}
	return c.Do(req)
}

// DeleteGuildRole deletes a role, which also takes it from every member:
// DELETE /guilds/{guild}/roles/{role}. Discord returns 204. It needs the
// Manage Roles permission, and a role below the bot's highest.
func (c *Client) DeleteGuildRole(ctx context.Context, guildID, roleID int64) (*http.Response, error) {
	u := apiURL + "/guilds/" + strconv.FormatInt(guildID, 10) + "/roles/" + strconv.FormatInt(roleID, 10)
	req, err := http.NewRequestWithContext(ctx, http.MethodDelete, u, nil)
	if err != nil {
		return nil, err
	}
	return c.Do(req)
}

// CreateDM opens the direct-message channel with a user, or returns the one
// already open: POST /users/@me/channels. Discord returns 200 with the
// channel.
func (c *Client) CreateDM(ctx context.Context, recipientID int64) (*http.Response, error) {
	req, err := newJSONRequest(ctx, http.MethodPost, apiURL+"/users/@me/channels", createDMRequest{RecipientID: recipientID})
	if err != nil {
		return nil, err
	}
	return c.Do(req)
}

// CreateMessage posts a message in a channel, a server's or a DM:
// POST /channels/{channel}/messages. Discord returns 200 with the message. A
// message with Files is sent as a multipart body.
func (c *Client) CreateMessage(ctx context.Context, channelID int64, body MessageRequest) (*http.Response, error) {
	u := apiURL + "/channels/" + strconv.FormatInt(channelID, 10) + "/messages"
	body = withAttachments(body)
	req, err := newMessageRequest(ctx, http.MethodPost, u, body, body.Files)
	if err != nil {
		return nil, err
	}
	return c.Do(req)
}

// withAttachments returns m with Attachments listing its Files, which Discord
// needs to match each uploaded file to the message. A message without files
// is returned as it is.
func withAttachments(m MessageRequest) MessageRequest {
	if len(m.Files) == 0 {
		return m
	}
	m.Attachments = make([]AttachmentRequest, len(m.Files))
	for i, f := range m.Files {
		m.Attachments[i] = AttachmentRequest{ID: i, Filename: f.Name}
	}
	return m
}

// newMessageRequest returns a request whose body is payload as JSON or, with
// files, a multipart/form-data body: payload as the payload_json part, then
// each file as files[n], n being its index. Either body is an in-memory
// reader, so Do can send it again after a 429.
func newMessageRequest(ctx context.Context, method, u string, payload any, files []File) (*http.Request, error) {
	if len(files) == 0 {
		return newJSONRequest(ctx, method, u, payload)
	}
	data, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	part, err := w.CreatePart(textproto.MIMEHeader{
		"Content-Disposition": {`form-data; name="payload_json"`},
		"Content-Type":        {"application/json"},
	})
	if err != nil {
		return nil, err
	}
	if _, err := part.Write(data); err != nil {
		return nil, err
	}
	for i, f := range files {
		part, err := w.CreatePart(textproto.MIMEHeader{
			"Content-Disposition": {multipart.FileContentDisposition("files["+strconv.Itoa(i)+"]", f.Name)},
			"Content-Type":        {cmp.Or(mime.TypeByExtension(path.Ext(f.Name)), "application/octet-stream")},
		})
		if err != nil {
			return nil, err
		}
		if _, err := part.Write(f.Data); err != nil {
			return nil, err
		}
	}
	if err := w.Close(); err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, method, u, bytes.NewReader(buf.Bytes()))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", w.FormDataContentType())
	return req, nil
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
