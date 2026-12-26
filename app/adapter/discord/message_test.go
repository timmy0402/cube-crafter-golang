package discord

import (
	"encoding/json/v2"
	"testing"
)

func TestInteractionCallbackRequestJSON(t *testing.T) {
	tests := []struct {
		name string
		r    InteractionCallbackRequest
		want string
	}{
		{
			"message",
			InteractionCallbackRequest{Type: CallbackUpdateMessage, Data: &MessageRequest{Content: "done"}},
			`{"type":7,"data":{"content":"done"}}`,
		},
		{
			"bare acknowledgement",
			InteractionCallbackRequest{Type: CallbackDeferredUpdateMessage},
			`{"type":6}`,
		},
		{
			"private deferral",
			InteractionCallbackRequest{Type: CallbackDeferredChannelMessage, Data: &MessageRequest{Flags: MessageFlagEphemeral}},
			`{"type":5,"data":{"flags":64}}`,
		},
		{
			"modal",
			InteractionCallbackRequest{Type: CallbackModal, Modal: &ModalRequest{
				CustomID: "reminder/custom",
				Title:    "Daily Reminder",
				Components: []ComponentRequest{
					LabelRequest{Label: "IANA Timezone", Component: TextInputRequest{CustomID: "tz", Style: TextInputShort, Required: true}},
				},
			}},
			`{"type":9,"data":{"custom_id":"reminder/custom","title":"Daily Reminder","components":[{"type":18,"label":"IANA Timezone","component":{"type":4,"custom_id":"tz","style":1,"required":true}}]}}`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := json.Marshal(tt.r)
			if err != nil {
				t.Fatal(err)
			}
			if string(got) != tt.want {
				t.Errorf("JSON = %s\nwant   %s", got, tt.want)
			}
		})
	}
}

// On an edit, leaving Components nil keeps the message's buttons, while an
// empty slice removes them: only the second sends "components".
func TestMessageRequestComponentsNilOrEmpty(t *testing.T) {
	tests := []struct {
		name       string
		components []ComponentRequest
		want       string
	}{
		{"nil leaves them", nil, `{"content":"x"}`},
		{"empty removes them", []ComponentRequest{}, `{"content":"x","components":[]}`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := json.Marshal(MessageRequest{Content: "x", Components: tt.components})
			if err != nil {
				t.Fatal(err)
			}
			if string(got) != tt.want {
				t.Errorf("JSON = %s, want %s", got, tt.want)
			}
		})
	}
}

// Attachments follow the same rule: on an edit, nil keeps the message's files,
// and an empty slice removes them.
func TestMessageRequestAttachmentsNilOrEmpty(t *testing.T) {
	tests := []struct {
		name        string
		attachments []AttachmentRequest
		want        string
	}{
		{"nil leaves them", nil, `{"content":"x"}`},
		{"empty removes them", []AttachmentRequest{}, `{"content":"x","attachments":[]}`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := json.Marshal(MessageRequest{Content: "x", Attachments: tt.attachments})
			if err != nil {
				t.Fatal(err)
			}
			if string(got) != tt.want {
				t.Errorf("JSON = %s, want %s", got, tt.want)
			}
		})
	}
}

// A message with files lists them in attachments, even when the caller set an
// empty list to remove the old ones: the new files replace them.
func TestWithAttachmentsReplacesEmptyList(t *testing.T) {
	m := withAttachments(MessageRequest{Attachments: []AttachmentRequest{}, Files: []File{{Name: "1.png"}}})
	if len(m.Attachments) != 1 || m.Attachments[0] != (AttachmentRequest{ID: 0, Filename: "1.png"}) {
		t.Errorf("attachments = %+v, want only the new file", m.Attachments)
	}
}
