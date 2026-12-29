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
	// MemberRoles are the IDs of the user's roles in the guild, @everyone left
	// out. Empty in a DM.
	MemberRoles []int64
	Locale      string
	Data        CommandData   // set for InteractionApplicationCommand
	Component   ComponentData // set for InteractionComponent and InteractionModalSubmit
}

// ComponentData is the component a user clicked or chose from, or the modal
// they submitted.
type ComponentData struct {
	CustomID string
	Type     ComponentType // the component used; 0 for a modal submit
	Values   []string      // the options chosen in a select
	// Inputs holds what the user typed in a modal, by each text input's
	// custom ID.
	Inputs map[string]string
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
// Discord sends member in a guild and user in a DM. Data is decoded once the
// type is known, because its shape depends on it.
type interactionCreateResponse struct {
	ID            int64           `json:"id,string"`
	ApplicationID int64           `json:"application_id,string"`
	Type          InteractionType `json:"type"`
	Token         string          `json:"token"`
	GuildID       int64           `json:"guild_id,string"`
	ChannelID     int64           `json:"channel_id,string"`
	Member        *memberResponse `json:"member"`
	User          *userResponse   `json:"user"`
	Locale        string          `json:"locale"`
	Data          jsontext.Value  `json:"data"`
}

type memberResponse struct {
	User  userResponse `json:"user"`
	Roles []string     `json:"roles"` // role IDs, as snowflake strings
}

type userResponse struct {
	ID         int64  `json:"id,string"`
	Username   string `json:"username"`
	GlobalName string `json:"global_name"`
}

// commandDataResponse is the "data" of a slash command or an autocomplete.
type commandDataResponse struct {
	ID      int64                   `json:"id,string"` // the command's snowflake
	Name    string                  `json:"name"`
	Type    CommandType             `json:"type"`
	Options []commandOptionResponse `json:"options"`
}

// componentDataResponse is the "data" of a component interaction (custom_id,
// component_type, values) or of a modal submit (custom_id, components). Its
// "id", when present, is the component's own integer, not a snowflake, so it
// isn't read: decoding it as a command's ID would fail the whole interaction.
type componentDataResponse struct {
	CustomID      string                       `json:"custom_id"`
	ComponentType ComponentType                `json:"component_type"`
	Values        []string                     `json:"values"`
	Components    []submittedComponentResponse `json:"components"`
}

// submittedComponentResponse is one component of a submitted modal. A Label
// holds its input in component; an action row, the older layout, holds inputs
// in components. A text input carries custom_id and value.
type submittedComponentResponse struct {
	Type       ComponentType                `json:"type"`
	CustomID   string                       `json:"custom_id"`
	Value      string                       `json:"value"`
	Component  *submittedComponentResponse  `json:"component"`
	Components []submittedComponentResponse `json:"components"`
}

type commandOptionResponse struct {
	Name    string                  `json:"name"`
	Type    OptionType              `json:"type"`
	Value   jsontext.Value          `json:"value"`
	Options []commandOptionResponse `json:"options"`
}

// DecodeInteraction converts the data of an INTERACTION_CREATE event. It fails
// if the interaction has no ID or token, since it could not be answered, or if
// its data doesn't decode as its type's.
func DecodeInteraction(data jsontext.Value) (Interaction, error) {
	var r interactionCreateResponse
	if err := json.Unmarshal(data, &r, decodeOpts); err != nil {
		return Interaction{}, fmt.Errorf("discord: decode interaction: %w", err)
	}
	if r.ID == 0 || r.Token == "" {
		return Interaction{}, errors.New("discord: decode interaction: no id or token")
	}

	var (
		u     userResponse
		roles []int64
	)
	switch {
	case r.Member != nil:
		var err error
		if roles, err = roleIDs(r.Member.Roles); err != nil {
			return Interaction{}, fmt.Errorf("discord: decode interaction: %w", err)
		}
		u = r.Member.User
	case r.User != nil:
		u = *r.User
	}
	in := Interaction{
		ID:            r.ID,
		ApplicationID: r.ApplicationID,
		Type:          r.Type,
		Token:         r.Token,
		GuildID:       r.GuildID,
		ChannelID:     r.ChannelID,
		User:          User(u),
		MemberRoles:   roles,
		Locale:        r.Locale,
	}
	if len(r.Data) == 0 {
		return in, nil
	}
	switch r.Type {
	case InteractionApplicationCommand, InteractionAutocomplete:
		var d commandDataResponse
		if err := json.Unmarshal(r.Data, &d, decodeOpts); err != nil {
			return Interaction{}, fmt.Errorf("discord: decode command data: %w", err)
		}
		in.Data = CommandData{ID: d.ID, Name: d.Name, Type: d.Type, Options: convertOptions(d.Options)}
	case InteractionComponent, InteractionModalSubmit:
		var d componentDataResponse
		if err := json.Unmarshal(r.Data, &d, decodeOpts); err != nil {
			return Interaction{}, fmt.Errorf("discord: decode component data: %w", err)
		}
		in.Component = ComponentData{
			CustomID: d.CustomID,
			Type:     d.ComponentType,
			Values:   d.Values,
			Inputs:   textInputs(d.Components),
		}
	}
	return in, nil
}

// textInputs collects the text inputs of a submitted modal by custom ID,
// wherever they sit: in a Label or in an action row. It returns nil when
// there are none.
func textInputs(comps []submittedComponentResponse) map[string]string {
	var inputs map[string]string
	var walk func(c submittedComponentResponse)
	walk = func(c submittedComponentResponse) {
		if c.Type == ComponentTextInput && c.CustomID != "" {
			if inputs == nil {
				inputs = make(map[string]string)
			}
			inputs[c.CustomID] = c.Value
		}
		if c.Component != nil {
			walk(*c.Component)
		}
		for _, child := range c.Components {
			walk(child)
		}
	}
	for _, c := range comps {
		walk(c)
	}
	return inputs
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
