package discord

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"slices"
)

// decodeOpts keeps a single malformed corner of a payload from discarding the
// whole interaction, as the gateway does for its own payloads.
var decodeOpts = json.JoinOptions(
	jsontext.AllowDuplicateNames(true),
	jsontext.AllowInvalidUTF8(true),
)

// InteractionType says what the user did to start an interaction.
type InteractionType int

// Interaction types that arrive over the gateway. PING (1) is only sent to
// HTTP interaction endpoints.
const (
	InteractionApplicationCommand InteractionType = 2
	InteractionComponent          InteractionType = 3
	InteractionAutocomplete       InteractionType = 4
	InteractionModalSubmit        InteractionType = 5
)

// Interaction is an INTERACTION_CREATE event, converted for the router.
type Interaction struct {
	ID            int64
	ApplicationID int64
	Type          InteractionType
	Token         string // valid for 15 minutes; answers and edits this interaction
	GuildID       int64  // 0 when the command was used in a DM
	ChannelID     int64
	User          User // the member's user in a guild, the user in a DM
	Locale        string
	Data          CommandData // set for InteractionApplicationCommand
}

// User is the person who started an interaction.
type User struct {
	ID         int64
	Username   string
	GlobalName string // display name; empty if the user has none
}

// CommandData is the slash command that was used, with its options.
type CommandData struct {
	ID      int64
	Name    string
	Type    CommandType
	Options []CommandOption
}

// CommandOption is one option the user filled in. A subcommand or a
// subcommand group has no Value; its own options are in Options.
type CommandOption struct {
	Name    string
	Type    OptionType
	Value   jsontext.Value // a JSON string, number or boolean, undecoded
	Options []CommandOption
}

// StringOption returns the value of the string option called name. ok is false
// when the user left it out. It fails if the value isn't a JSON string.
func (d CommandData) StringOption(name string) (v string, ok bool, err error) {
	return d.option[string](name)
}

// IntOption returns the value of the integer option called name. ok is false
// when the user left it out. It fails if the value isn't a JSON integer.
func (d CommandData) IntOption(name string) (v int64, ok bool, err error) {
	return d.option[int64](name)
}

// option decodes the value of the option called name. It searches the options
// of the subcommand that was used, if there is one, and otherwise those of the
// command. A subcommand is always the only option at its level.
func (d CommandData) option[T any](name string) (v T, ok bool, err error) {
	opts := d.Options
	for len(opts) == 1 && (opts[0].Type == OptionSubCommandGroup || opts[0].Type == OptionSubCommand) {
		opts = opts[0].Options
	}
	i := slices.IndexFunc(opts, func(o CommandOption) bool { return o.Name == name })
	if i < 0 {
		return v, false, nil
	}
	if err := json.Unmarshal(opts[i].Value, &v); err != nil {
		return v, false, fmt.Errorf("discord: option %s: %w", name, err)
	}
	return v, true, nil
}

// interactionCreateResponse is the "d" of an INTERACTION_CREATE dispatch.
// Discord sends member in a guild and user in a DM.
type interactionCreateResponse struct {
	ID            int64               `json:"id,string"`
	ApplicationID int64               `json:"application_id,string"`
	Type          InteractionType     `json:"type"`
	Token         string              `json:"token"`
	GuildID       int64               `json:"guild_id,string"`
	ChannelID     int64               `json:"channel_id,string"`
	Member        *memberResponse     `json:"member"`
	User          *userResponse       `json:"user"`
	Locale        string              `json:"locale"`
	Data          commandDataResponse `json:"data"`
}

type memberResponse struct {
	User userResponse `json:"user"`
}

type userResponse struct {
	ID         int64  `json:"id,string"`
	Username   string `json:"username"`
	GlobalName string `json:"global_name"`
}

type commandDataResponse struct {
	ID      int64                   `json:"id,string"`
	Name    string                  `json:"name"`
	Type    CommandType             `json:"type"`
	Options []commandOptionResponse `json:"options"`
}

type commandOptionResponse struct {
	Name    string                  `json:"name"`
	Type    OptionType              `json:"type"`
	Value   jsontext.Value          `json:"value"`
	Options []commandOptionResponse `json:"options"`
}

// DecodeInteraction converts the data of an INTERACTION_CREATE event. It fails
// if the interaction has no ID or token, since it could not be answered.
func DecodeInteraction(data jsontext.Value) (Interaction, error) {
	var r interactionCreateResponse
	if err := json.Unmarshal(data, &r, decodeOpts); err != nil {
		return Interaction{}, fmt.Errorf("discord: decode interaction: %w", err)
	}
	if r.ID == 0 || r.Token == "" {
		return Interaction{}, errors.New("discord: decode interaction: no id or token")
	}

	var u userResponse
	switch {
	case r.Member != nil:
		u = r.Member.User
	case r.User != nil:
		u = *r.User
	}
	return Interaction{
		ID:            r.ID,
		ApplicationID: r.ApplicationID,
		Type:          r.Type,
		Token:         r.Token,
		GuildID:       r.GuildID,
		ChannelID:     r.ChannelID,
		User:          User{ID: u.ID, Username: u.Username, GlobalName: u.GlobalName},
		Locale:        r.Locale,
		Data: CommandData{
			ID:      r.Data.ID,
			Name:    r.Data.Name,
			Type:    r.Data.Type,
			Options: convertOptions(r.Data.Options),
		},
	}, nil
}

func convertOptions(opts []commandOptionResponse) []CommandOption {
	if len(opts) == 0 {
		return nil
	}
	out := make([]CommandOption, len(opts))
	for i, o := range opts {
		out[i] = CommandOption{Name: o.Name, Type: o.Type, Value: o.Value, Options: convertOptions(o.Options)}
	}
	return out
}
