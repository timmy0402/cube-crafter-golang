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
	// Attachments lists the files uploaded with the message. The client fills
	// it from Files; set Files instead.
	Attachments []AttachmentRequest `json:"attachments,omitempty"`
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
}

// EmbedImageRequest is the large picture of an embed.
type EmbedImageRequest struct {
	URL string `json:"url"` // https://… or attachment://<file name>
}

// EmbedFieldRequest is one field of an embed. Name and Value are required.
type EmbedFieldRequest struct {
	Name   string `json:"name"`
	Value  string `json:"value"`
	Inline bool   `json:"inline,omitzero"`
}
