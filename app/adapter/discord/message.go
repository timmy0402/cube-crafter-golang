package discord

import "encoding/json/v2"

// CallbackType is how an interaction is answered.
type CallbackType int

// Callback types for answering commands, components and modals.
const (
	// CallbackChannelMessage replies with a message.
	CallbackChannelMessage CallbackType = 4
	// CallbackDeferredChannelMessage shows "thinking…"; the message follows as
	// an edit of the original response.
	CallbackDeferredChannelMessage CallbackType = 5
	// CallbackDeferredUpdateMessage acknowledges a component click; the
	// message it is on is edited later, or not at all.
	CallbackDeferredUpdateMessage CallbackType = 6
	// CallbackUpdateMessage edits the message the component is on.
	CallbackUpdateMessage CallbackType = 7
	// CallbackModal shows a form. It answers a command or a component, never
	// a modal submit, and can't follow a deferral.
	CallbackModal CallbackType = 9
)

// MessageFlags is a bit set of message flags.
type MessageFlags int

// MessageFlagEphemeral makes a reply visible only to the user who used the
// command.
const MessageFlagEphemeral MessageFlags = 1 << 6

// InteractionCallbackRequest is the body of
// POST /interactions/{id}/{token}/callback. Data is the message of a type 4
// or 7; Modal is the form of a type 9. A type 6 carries neither, and neither
// does a type 5, unless its reply is private: then Data has only
// MessageFlagEphemeral, the one flag Discord takes there.
type InteractionCallbackRequest struct {
	Type  CallbackType    `json:"type"`
	Data  *MessageRequest `json:"data,omitzero"`
	Modal *ModalRequest   `json:"-"`
}

// MarshalJSON sends Modal as the data of a modal callback.
func (r InteractionCallbackRequest) MarshalJSON() ([]byte, error) {
	if r.Modal != nil {
		return json.Marshal(struct {
			Type CallbackType  `json:"type"`
			Data *ModalRequest `json:"data"`
		}{r.Type, r.Modal})
	}
	type plain InteractionCallbackRequest // without this method
	return json.Marshal(plain(r))
}

// MessageRequest is the content of a message the bot sends.
type MessageRequest struct {
	Content string         `json:"content,omitempty"`
	Embeds  []EmbedRequest `json:"embeds,omitempty"` // at most 10
	// Components are the message's action rows, at most 5. On an edit, nil
	// leaves the message's components as they are, and an empty, non-nil
	// slice removes them all.
	Components []ComponentRequest `json:"components,omitzero"`
	Flags      MessageFlags       `json:"flags,omitzero"`
	// Attachments lists the files uploaded with the message. The client fills
	// it from Files; set Files instead. On an edit, a message keeps only the
	// files this list names, so the one reason to set it is an empty, non-nil
	// slice, which removes every file; nil, with no Files, leaves them as they
	// are.
	Attachments []AttachmentRequest `json:"attachments,omitzero"`
	// Files are uploaded with the message, as parts of a multipart body rather
	// than in the JSON. An embed shows one with the URL "attachment://" + Name.
	Files []File `json:"-"`
}

// AttachmentRequest names a file uploaded with a message. ID is the file's
// index in MessageRequest.Files.
type AttachmentRequest struct {
	ID       int    `json:"id"`
	Filename string `json:"filename"`
}

// File is a file uploaded with a message.
type File struct {
	Name string // the file name users see, such as "rubiks_cube.png"
	Data []byte
}

// EmbedRequest is a rich embed in a message.
type EmbedRequest struct {
	Title       string              `json:"title,omitempty"`
	Description string              `json:"description,omitempty"`
	URL         string              `json:"url,omitempty"`
	Color       int                 `json:"color,omitzero"` // 0xRRGGBB
	Fields      []EmbedFieldRequest `json:"fields,omitempty"`
	Image       *EmbedImageRequest  `json:"image,omitzero"`
	Footer      *EmbedFooterRequest `json:"footer,omitzero"`
}

// EmbedImageRequest is the large picture of an embed.
type EmbedImageRequest struct {
	URL string `json:"url"` // https://… or attachment://<file name>
}

// EmbedFooterRequest is the small line at the bottom of an embed.
type EmbedFooterRequest struct {
	Text string `json:"text"` // at most 2,048 characters
}

// EmbedFieldRequest is one field of an embed. Name and Value are required.
type EmbedFieldRequest struct {
	Name   string `json:"name"`
	Value  string `json:"value"`
	Inline bool   `json:"inline,omitzero"`
}
