package discord

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"time"

	"cubecrafter/app/adapter/discord/gateway"
	"cubecrafter/app/usecase"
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

// Routes name each call in errors. They use placeholders instead of the real
// path, so an interaction token never reaches a log.
const (
	routeGatewayBot          = "GET /gateway/bot"
	routeInteractionCallback = "POST /interactions/{id}/{token}/callback"
	routeEditOriginal        = "PATCH /webhooks/{app}/{token}/messages/@original"
	routeFollowup            = "POST /webhooks/{app}/{token}"
	routeGlobalCommands      = "PUT /applications/{app}/commands"
	routeGuildCommands       = "PUT /applications/{app}/guilds/{guild}/commands"
	routeGuildMembers        = "GET /guilds/{guild}/members"
	routeGuild               = "GET /guilds/{guild}"
	routeGuildMember         = "GET /guilds/{guild}/members/{user}"
	routeAddMemberRole       = "PUT /guilds/{guild}/members/{user}/roles/{role}"
	routeRemoveMemberRole    = "DELETE /guilds/{guild}/members/{user}/roles/{role}"
	routeGuildRoles          = "GET /guilds/{guild}/roles"
	routeCreateRole          = "POST /guilds/{guild}/roles"
	routeDeleteRole          = "DELETE /guilds/{guild}/roles/{role}"
	routeCreateDM            = "POST /users/@me/channels"
	routeCreateMessage       = "POST /channels/{channel}/messages"
)

// guildMemberPageSize is the most members one GET /guilds/{guild}/members
// returns.
const guildMemberPageSize = 1000

// guildMemberResponse is one member in the body of GET /guilds/{guild}/members.
// Only the user is read. Discord marks it optional, so a member may lack one.
type guildMemberResponse struct {
	User *userResponse `json:"user"`
}

// guildResponse is the body of GET /guilds/{guild}. Only the name is read.
type guildResponse struct {
	Name string `json:"name"`
}

// GatewayBot fetches the gateway URL, the recommended shard count and the
// session start limit. It satisfies gateway.BotInfoSource.
func (s *Service) GatewayBot(ctx context.Context) (gateway.BotInfo, error) {
	resp, err := s.client.GetGatewayBot(ctx)
	if err != nil {
		return gateway.BotInfo{}, requestError(routeGatewayBot, err)
	}
	defer resp.Body.Close()
	if err := checkStatus(resp, routeGatewayBot); err != nil {
		return gateway.BotInfo{}, err
	}

	var r gatewayBotResponse
	if err := json.UnmarshalRead(resp.Body, &r); err != nil {
		return gateway.BotInfo{}, fmt.Errorf("discord: decode %s: %w", routeGatewayBot, err)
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

// RespondInteraction answers an interaction with r. It satisfies
// endpoints.Responder.
func (s *Service) RespondInteraction(ctx context.Context, interactionID int64, token string, r InteractionCallbackRequest) error {
	resp, err := s.client.CreateInteractionResponse(ctx, interactionID, token, r)
	if err != nil {
		return requestError(routeInteractionCallback, err)
	}
	defer resp.Body.Close()
	return checkStatus(resp, routeInteractionCallback)
}

// EditOriginalResponse replaces the reply to an interaction with m: after a
// deferral, this is the answer. An edit can't change whether the reply is
// ephemeral, so m's Flags may not set MessageFlagEphemeral. It satisfies
// endpoints.Responder.
func (s *Service) EditOriginalResponse(ctx context.Context, appID int64, token string, m MessageRequest) error {
	resp, err := s.client.EditOriginalInteractionResponse(ctx, appID, token, m)
	if err != nil {
		return requestError(routeEditOriginal, err)
	}
	defer resp.Body.Close()
	return checkStatus(resp, routeEditOriginal)
}

// SendFollowup sends m as another message for an interaction, after its reply.
// Unlike an edit, it can be ephemeral when the reply was not. It satisfies
// endpoints.Responder.
func (s *Service) SendFollowup(ctx context.Context, appID int64, token string, m MessageRequest) error {
	resp, err := s.client.CreateFollowupMessage(ctx, appID, token, m)
	if err != nil {
		return requestError(routeFollowup, err)
	}
	defer resp.Body.Close()
	return checkStatus(resp, routeFollowup)
}

// RegisterCommands replaces the application's commands with cmds: in one guild,
// or globally when guildID is 0. A guild's commands update at once.
func (s *Service) RegisterCommands(ctx context.Context, appID, guildID int64, cmds []ApplicationCommandRequest) error {
	var (
		route string
		resp  *http.Response
		err   error
	)
	if guildID == 0 {
		route = routeGlobalCommands
		resp, err = s.client.BulkOverwriteGlobalCommands(ctx, appID, cmds)
	} else {
		route = routeGuildCommands
		resp, err = s.client.BulkOverwriteGuildCommands(ctx, appID, guildID, cmds)
	}
	if err != nil {
		return requestError(route, err)
	}
	defer resp.Body.Close()
	return checkStatus(resp, route)
}

// GuildMemberIDs returns the user ID of every member of a guild, bots
// included. It pages through GET /guilds/{guild}/members, 1,000 members a
// call, each page starting after the highest user ID of the one before, until
// a page comes back short. It needs the Server Members intent enabled on the
// application; without it Discord refuses the call.
func (s *Service) GuildMemberIDs(ctx context.Context, guildID int64) ([]int64, error) {
	var (
		ids   []int64
		after int64
	)
	for {
		page, err := s.guildMemberPage(ctx, guildID, after)
		if err != nil {
			return nil, err
		}
		highest := after
		for _, m := range page {
			if m.User == nil {
				continue
			}
			ids = append(ids, m.User.ID)
			highest = max(highest, m.User.ID)
		}
		if len(page) < guildMemberPageSize {
			return ids, nil
		}
		if highest == after {
			// Asking again would return the same page forever.
			return nil, fmt.Errorf("discord: %s: a full page of guild %d after user %d has no higher user ID", routeGuildMembers, guildID, after)
		}
		after = highest
	}
}

// guildMemberPage fetches the members of a guild whose user ID is above after.
func (s *Service) guildMemberPage(ctx context.Context, guildID, after int64) ([]guildMemberResponse, error) {
	resp, err := s.client.ListGuildMembers(ctx, guildID, after, guildMemberPageSize)
	if err != nil {
		return nil, requestError(routeGuildMembers, err)
	}
	defer resp.Body.Close()
	if err := checkStatus(resp, routeGuildMembers); err != nil {
		return nil, err
	}
	var page []guildMemberResponse
	if err := json.UnmarshalRead(resp.Body, &page, decodeOpts); err != nil {
		return nil, fmt.Errorf("discord: decode %s: %w", routeGuildMembers, err)
	}
	return page, nil
}

// GuildName returns the name of a guild the bot is in. GET /guilds/{guild}
// needs no intent.
func (s *Service) GuildName(ctx context.Context, guildID int64) (string, error) {
	resp, err := s.client.GetGuild(ctx, guildID)
	if err != nil {
		return "", requestError(routeGuild, err)
	}
	defer resp.Body.Close()
	if err := checkStatus(resp, routeGuild); err != nil {
		return "", err
	}
	var g guildResponse
	if err := json.UnmarshalRead(resp.Body, &g, decodeOpts); err != nil {
		return "", fmt.Errorf("discord: decode %s: %w", routeGuild, err)
	}
	return g.Name, nil
}

// GuildMember returns a member of a guild. Unlike the member list,
// GET /guilds/{guild}/members/{user} needs no intent.
func (s *Service) GuildMember(ctx context.Context, guildID, userID int64) (usecase.GuildMember, error) {
	resp, err := s.client.GetGuildMember(ctx, guildID, userID)
	if err != nil {
		return usecase.GuildMember{}, requestError(routeGuildMember, err)
	}
	defer resp.Body.Close()
	if err := checkStatus(resp, routeGuildMember); err != nil {
		return usecase.GuildMember{}, err
	}
	var m struct {
		Roles   []string `json:"roles"`
		Pending bool     `json:"pending"` // absent means false
	}
	if err := json.UnmarshalRead(resp.Body, &m, decodeOpts); err != nil {
		return usecase.GuildMember{}, fmt.Errorf("discord: decode %s: %w", routeGuildMember, err)
	}
	ids, err := roleIDs(m.Roles)
	if err != nil {
		return usecase.GuildMember{}, fmt.Errorf("discord: decode %s: %w", routeGuildMember, err)
	}
	return usecase.GuildMember{RoleIDs: ids, Pending: m.Pending}, nil
}

// AddMemberRole gives a member a role.
func (s *Service) AddMemberRole(ctx context.Context, guildID, userID, roleID int64) error {
	resp, err := s.client.AddGuildMemberRole(ctx, guildID, userID, roleID)
	if err != nil {
		return requestError(routeAddMemberRole, err)
	}
	defer resp.Body.Close()
	return checkStatus(resp, routeAddMemberRole)
}

// RemoveMemberRole takes a role from a member.
func (s *Service) RemoveMemberRole(ctx context.Context, guildID, userID, roleID int64) error {
	resp, err := s.client.RemoveGuildMemberRole(ctx, guildID, userID, roleID)
	if err != nil {
		return requestError(routeRemoveMemberRole, err)
	}
	defer resp.Body.Close()
	return checkStatus(resp, routeRemoveMemberRole)
}

// GuildRoles returns a guild's roles, @everyone included, in no order.
func (s *Service) GuildRoles(ctx context.Context, guildID int64) ([]Role, error) {
	resp, err := s.client.ListGuildRoles(ctx, guildID)
	if err != nil {
		return nil, requestError(routeGuildRoles, err)
	}
	defer resp.Body.Close()
	if err := checkStatus(resp, routeGuildRoles); err != nil {
		return nil, err
	}
	var found []roleResponse
	if err := json.UnmarshalRead(resp.Body, &found, decodeOpts); err != nil {
		return nil, fmt.Errorf("discord: decode %s: %w", routeGuildRoles, err)
	}
	roles := make([]Role, len(found))
	for i, r := range found {
		roles[i] = Role(r)
	}
	return roles, nil
}

// CreateRole creates a role with this name in a guild and returns its ID. The
// role has no color and no permissions of its own.
func (s *Service) CreateRole(ctx context.Context, guildID int64, name string) (int64, error) {
	resp, err := s.client.CreateGuildRole(ctx, guildID, createRoleRequest{Name: name})
	if err != nil {
		return 0, requestError(routeCreateRole, err)
	}
	defer resp.Body.Close()
	if err := checkStatus(resp, routeCreateRole); err != nil {
		return 0, err
	}
	var r roleResponse
	if err := json.UnmarshalRead(resp.Body, &r, decodeOpts); err != nil {
		return 0, fmt.Errorf("discord: decode %s: %w", routeCreateRole, err)
	}
	if r.ID == 0 {
		return 0, fmt.Errorf("discord: %s: no role ID in the response", routeCreateRole)
	}
	return r.ID, nil
}

// DeleteRole deletes a role from a guild, and so from every member.
func (s *Service) DeleteRole(ctx context.Context, guildID, roleID int64) error {
	resp, err := s.client.DeleteGuildRole(ctx, guildID, roleID)
	if err != nil {
		return requestError(routeDeleteRole, err)
	}
	defer resp.Body.Close()
	return checkStatus(resp, routeDeleteRole)
}

// SendDM sends m to a user as a direct message: it opens the DM channel (or
// gets the one already open), then posts m in it. Its error wraps
// usecase.ErrRecipientUnreachable when Discord says the user can't be
// messaged, such as when they don't accept direct messages.
func (s *Service) SendDM(ctx context.Context, userID int64, m MessageRequest) error {
	resp, err := s.client.CreateDM(ctx, userID)
	if err != nil {
		return requestError(routeCreateDM, err)
	}
	defer resp.Body.Close()
	if err := checkStatus(resp, routeCreateDM); err != nil {
		return err
	}
	var ch channelResponse
	if err := json.UnmarshalRead(resp.Body, &ch, decodeOpts); err != nil {
		return fmt.Errorf("discord: decode %s: %w", routeCreateDM, err)
	}
	if ch.ID == 0 {
		return fmt.Errorf("discord: %s: no channel ID in the response", routeCreateDM)
	}
	return s.SendMessage(ctx, ch.ID, m)
}

// SendMessage posts m in a channel. In a server's channel the bot needs
// permission to post there; otherwise the error is an *APIError with status
// 403.
func (s *Service) SendMessage(ctx context.Context, channelID int64, m MessageRequest) error {
	resp, err := s.client.CreateMessage(ctx, channelID, m)
	if err != nil {
		return requestError(routeCreateMessage, err)
	}
	defer resp.Body.Close()
	return checkStatus(resp, routeCreateMessage)
}

// requestError wraps an error from sending a request. A *url.Error repeats
// the full URL, interaction token included, so only its cause is kept.
func requestError(route string, err error) error {
	if ue, ok := errors.AsType[*url.Error](err); ok {
		err = ue.Err
	}
	return fmt.Errorf("discord: %s: %w", route, err)
}

// Discord's JSON error codes that mean a user can't be sent a direct message.
const (
	codeCannotMessageUser = 50007 // "Cannot send messages to this user"
	codeNoMutualGuilds    = 50278 // "… due to having no mutual guilds"
)

// Discord's JSON error codes for calls about roles.
const (
	codeUnknownGuild       = 10004 // "Unknown guild"
	codeUnknownMember      = 10007 // "Unknown member"
	codeUnknownRole        = 10011 // "Unknown role"
	codeTooManyRoles       = 30005 // "Maximum number of guild roles reached (250)"
	codeMissingAccess      = 50001 // "Missing access"
	codeMissingPermissions = 50013 // "You lack permissions to perform that action"
)

// APIError is a response from Discord with a status outside 2xx.
// errors.Is matches it with usecase.ErrRateLimited for a 429, which
// Client.Do gives back once its retries are spent or the wait wouldn't fit
// before the deadline: the request wasn't carried out. It matches
// usecase.ErrRecipientUnreachable when Discord says the user can't be sent a
// direct message, and usecase.ErrMissingPermission for any other 403. It
// matches usecase.ErrUnknownGuild, ErrUnknownMember, ErrUnknownRole or
// ErrTooManyRoles when Discord gives that as the reason.
type APIError struct {
	Route  string // the call, with placeholders: "POST /channels/{channel}/messages"
	Status int    // the HTTP status code
	Code   int    // Discord's JSON error code; 0 if the body had none
	text   string // the status and the start of the body
}

func (e *APIError) Error() string { return "discord: " + e.Route + ": " + e.text }

func (e *APIError) Unwrap() error {
	switch {
	case e.Status == http.StatusTooManyRequests:
		return usecase.ErrRateLimited
	case e.Code == codeCannotMessageUser || e.Code == codeNoMutualGuilds:
		return usecase.ErrRecipientUnreachable
	case e.Status == http.StatusForbidden || e.Code == codeMissingPermissions || e.Code == codeMissingAccess:
		return usecase.ErrMissingPermission
	case e.Code == codeUnknownGuild:
		return usecase.ErrUnknownGuild
	case e.Code == codeUnknownMember:
		return usecase.ErrUnknownMember
	case e.Code == codeUnknownRole:
		return usecase.ErrUnknownRole
	case e.Code == codeTooManyRoles:
		return usecase.ErrTooManyRoles
	}
	return nil
}

// checkStatus returns an *APIError for a non-2xx response, including the
// start of its body, which is where Discord explains what went wrong.
func checkStatus(resp *http.Response, route string) error {
	if resp.StatusCode >= 200 && resp.StatusCode <= 299 {
		return nil
	}
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<10))
	var b struct {
		Code int `json:"code"`
	}
	_ = json.Unmarshal(body, &b, decodeOpts) // the body may be cut short, or not JSON
	return &APIError{Route: route, Status: resp.StatusCode, Code: b.Code, text: resp.Status + ": " + string(body)}
}
