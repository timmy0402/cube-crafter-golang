package discord

// CallbackType is how an interaction is answered.
type CallbackType int

// Callback types for answering commands and components. A modal (9) needs its
// own data shape and is added with the first modal.
const (
	// CallbackChannelMessage replies with a message.
	CallbackChannelMessage CallbackType = 4
	// CallbackDeferredChannelMessage shows "thinking…"; the message follows as
	// an edit of the original response.
	CallbackDeferredChannelMessage CallbackType = 5
	// CallbackDeferredUpdateMessage acknowledges a component click; the
	// message it is on is edited later.
	CallbackDeferredUpdateMessage CallbackType = 6
	// CallbackUpdateMessage edits the message the component is on.
	CallbackUpdateMessage CallbackType = 7
)

// MessageFlags is a bit set of message flags.
type MessageFlags int

// MessageFlagEphemeral makes a reply visible only to the user who used the
// command.
const MessageFlagEphemeral MessageFlags = 1 << 6

// InteractionCallbackRequest is the body of
// POST /interactions/{id}/{token}/callback.
type InteractionCallbackRequest struct {
	Type CallbackType    `json:"type"`
	Data *MessageRequest `json:"data,omitzero"`
}

// MessageRequest is the content of a message the bot sends.
type MessageRequest struct {
	Content string         `json:"content,omitempty"`
	Embeds  []EmbedRequest `json:"embeds,omitempty"` // at most 10
	Flags   MessageFlags   `json:"flags,omitzero"`
}

// EmbedRequest is a rich embed in a message.
type EmbedRequest struct {
	Title       string              `json:"title,omitempty"`
	Description string              `json:"description,omitempty"`
	URL         string              `json:"url,omitempty"`
	Color       int                 `json:"color,omitzero"` // 0xRRGGBB
	Fields      []EmbedFieldRequest `json:"fields,omitempty"`
}

// EmbedFieldRequest is one field of an embed. Name and Value are required.
type EmbedFieldRequest struct {
	Name   string `json:"name"`
	Value  string `json:"value"`
	Inline bool   `json:"inline,omitzero"`
}
