package discord

import "encoding/json/v2"

// ComponentType is the kind of a message or modal component.
type ComponentType int

// The component types the bot sends or receives.
const (
	ComponentActionRow    ComponentType = 1
	ComponentButton       ComponentType = 2
	ComponentStringSelect ComponentType = 3
	ComponentTextInput    ComponentType = 4
	ComponentLabel        ComponentType = 18
)

// ComponentRequest is a component the bot sends. A message's components are
// ActionRowRequests, a modal's are LabelRequests. Each type writes its own
// "type" field.
type ComponentRequest interface {
	componentRequest()
}

// ActionRowRequest is one row of a message: up to 5 buttons, or one select.
type ActionRowRequest struct {
	Components []ComponentRequest `json:"components"`
}

// ButtonStyle is a button's color.
type ButtonStyle int

// Button styles. A link button (5) is never sent: it has no custom_id.
const (
	ButtonPrimary   ButtonStyle = 1 // blurple
	ButtonSecondary ButtonStyle = 2 // grey
	ButtonSuccess   ButtonStyle = 3 // green
	ButtonDanger    ButtonStyle = 4 // red
)

// ButtonRequest is a button. Clicking it sends a component interaction with
// its CustomID.
type ButtonRequest struct {
	Style ButtonStyle   `json:"style"`
	Label string        `json:"label,omitempty"` // at most 80 characters
	Emoji *EmojiRequest `json:"emoji,omitzero"`
	// CustomID is 1-100 characters, and no two components of one message may
	// share it.
	CustomID string `json:"custom_id"`
	Disabled bool   `json:"disabled,omitzero"`
}

// EmojiRequest is the emoji on a button: a Unicode emoji such as "⏰".
type EmojiRequest struct {
	Name string `json:"name"`
}

// StringSelectRequest is a drop-down list. The user picks one option, which
// arrives in ComponentData.Values.
type StringSelectRequest struct {
	CustomID    string                `json:"custom_id"`             // 1-100 characters
	Options     []SelectOptionRequest `json:"options"`               // 1-25
	Placeholder string                `json:"placeholder,omitempty"` // at most 150 characters
	Disabled    bool                  `json:"disabled,omitzero"`
}

// SelectOptionRequest is one option of a select.
type SelectOptionRequest struct {
	Label       string `json:"label"`                 // at most 100 characters
	Value       string `json:"value"`                 // at most 100 characters
	Description string `json:"description,omitempty"` // at most 100 characters
}

// LabelRequest is one field of a modal: a label, an optional description, and
// the input itself.
type LabelRequest struct {
	Label       string           `json:"label"`                 // at most 45 characters
	Description string           `json:"description,omitempty"` // at most 100 characters
	Component   ComponentRequest `json:"component"`
}

// TextInputStyle is the size of a text input.
type TextInputStyle int

// Text input styles.
const (
	TextInputShort     TextInputStyle = 1 // one line
	TextInputParagraph TextInputStyle = 2 // several lines
)

// TextInputRequest is a text field in a modal, inside a LabelRequest. What the
// user typed arrives in ComponentData.Inputs under CustomID.
type TextInputRequest struct {
	CustomID    string         `json:"custom_id"` // 1-100 characters
	Style       TextInputStyle `json:"style"`
	Placeholder string         `json:"placeholder,omitempty"` // at most 100 characters
	MinLength   int            `json:"min_length,omitzero"`
	MaxLength   int            `json:"max_length,omitzero"` // at most 4000
	Required    bool           `json:"required"`
}

// ModalRequest is a form shown with CallbackModal.
type ModalRequest struct {
	CustomID   string             `json:"custom_id"`  // 1-100 characters
	Title      string             `json:"title"`      // at most 45 characters
	Components []ComponentRequest `json:"components"` // 1-5 LabelRequests
}

func (ActionRowRequest) componentRequest()    {}
func (ButtonRequest) componentRequest()       {}
func (StringSelectRequest) componentRequest() {}
func (LabelRequest) componentRequest()        {}
func (TextInputRequest) componentRequest()    {}

// The MarshalJSON methods write each component's type before its fields. The
// plain types have the same fields without the method, so marshaling them
// doesn't recurse, and embedding one inlines its fields. (An "inline" field of
// a type parameter is not inlined, so there is no shared generic helper.)

func (c ActionRowRequest) MarshalJSON() ([]byte, error) {
	type plain ActionRowRequest
	return json.Marshal(struct {
		Type ComponentType `json:"type"`
		plain
	}{ComponentActionRow, plain(c)})
}

func (c ButtonRequest) MarshalJSON() ([]byte, error) {
	type plain ButtonRequest
	return json.Marshal(struct {
		Type ComponentType `json:"type"`
		plain
	}{ComponentButton, plain(c)})
}

func (c StringSelectRequest) MarshalJSON() ([]byte, error) {
	type plain StringSelectRequest
	return json.Marshal(struct {
		Type ComponentType `json:"type"`
		plain
	}{ComponentStringSelect, plain(c)})
}

func (c LabelRequest) MarshalJSON() ([]byte, error) {
	type plain LabelRequest
	return json.Marshal(struct {
		Type ComponentType `json:"type"`
		plain
	}{ComponentLabel, plain(c)})
}

func (c TextInputRequest) MarshalJSON() ([]byte, error) {
	type plain TextInputRequest
	return json.Marshal(struct {
		Type ComponentType `json:"type"`
		plain
	}{ComponentTextInput, plain(c)})
}
