package discord

// CommandType is the kind of application command.
type CommandType int

// CommandChatInput is a slash command.
const CommandChatInput CommandType = 1

// OptionType is the type of a command option.
type OptionType int

// Command option types.
const (
	OptionSubCommand      OptionType = 1
	OptionSubCommandGroup OptionType = 2
	OptionString          OptionType = 3
	OptionInteger         OptionType = 4
	OptionBoolean         OptionType = 5
	OptionUser            OptionType = 6
	OptionChannel         OptionType = 7
	OptionRole            OptionType = 8
	OptionMentionable     OptionType = 9
	OptionNumber          OptionType = 10
	OptionAttachment      OptionType = 11
)

// ApplicationCommandRequest is one command in a bulk overwrite. Contexts and
// integration types are left out, so Discord's defaults apply.
type ApplicationCommandRequest struct {
	Name        string                 `json:"name"`        // 1-32 characters, lowercase
	Description string                 `json:"description"` // 1-100 characters
	Type        CommandType            `json:"type,omitzero"`
	Options     []CommandOptionRequest `json:"options,omitempty"` // at most 25, required ones first
	// DefaultMemberPermissions is what a member needs for Discord to show them
	// the command and let them use it, unless a server's admins choose
	// otherwise. 0 leaves it out: everyone may use the command.
	DefaultMemberPermissions Permissions `json:"default_member_permissions,string,omitzero"`
}

// CommandOptionRequest is one option of a command, or a subcommand or group
// with its own Options.
type CommandOptionRequest struct {
	Type        OptionType             `json:"type"`
	Name        string                 `json:"name"`
	Description string                 `json:"description"`
	Required    bool                   `json:"required,omitzero"`
	Choices     []OptionChoiceRequest  `json:"choices,omitempty"` // at most 25
	Options     []CommandOptionRequest `json:"options,omitempty"`
	// MinValue and MaxValue bound an integer option. Discord refuses a value
	// outside them before the bot sees it.
	MinValue *int `json:"min_value,omitzero"`
	MaxValue *int `json:"max_value,omitzero"`
	// MaxLength is the most characters a string option takes, 1-6000, or 0 for
	// no limit of its own. Discord refuses a longer value before the bot sees
	// it.
	MaxLength int `json:"max_length,omitzero"`
}

// OptionChoiceRequest is one fixed choice for a string, integer or number
// option.
type OptionChoiceRequest struct {
	Name  string `json:"name"`
	Value any    `json:"value"`
}
