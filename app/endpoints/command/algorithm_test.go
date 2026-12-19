package command

import (
	"context"
	"testing"

	"cubecrafter/app/adapter/discord"
	"cubecrafter/app/catalog"
	"cubecrafter/app/endpoints/embed"
)

// everyPicture gives every picture as its own key.
type everyPicture struct{}

func (everyPicture) GetObject(_ context.Context, key string) ([]byte, error) {
	return []byte(key), nil
}

func TestAlgorithmDefinitions(t *testing.T) {
	tests := []struct {
		c    Command
		set  catalog.Set
		name string
		n    int
	}{
		{oll(catalog.Images{}), catalog.OLL, "oll", 15},
		{pll(catalog.Images{}), catalog.PLL, "pll", 3},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			d := tt.c.Definition
			if d.Name != tt.name {
				t.Errorf("name %q, want %q", d.Name, tt.name)
			}
			arg := optionNamed(t, d, "arg")
			if arg.Required || arg.Type != discord.OptionString || len(arg.Choices) != tt.n {
				t.Fatalf("arg = required %v, type %d, %d choices; want an optional choice of the %d groups", arg.Required, arg.Type, len(arg.Choices), tt.n)
			}
			for i, g := range catalog.Groups(tt.set) {
				if c := arg.Choices[i]; c.Name != g.Name || c.Value != g.Slug {
					t.Errorf("choice %d = %q → %v, want %q → %q", i, c.Name, c.Value, g.Name, g.Slug)
				}
			}
		})
	}
}

// Without a group, the public reply asks for one.
func TestAlgorithmsNoGroup(t *testing.T) {
	images, _ := catalog.Preload(t.Context(), everyPicture{})
	rr := route(t, oll(images), `[]`)
	rr.wantCalls(t, "callback 4")
	msg := rr.callbacks[0].Data
	e := wantEmbed(t, msg)
	if e.Title != embed.NoAlgorithmSelected().Title || len(msg.Files) != 0 || len(msg.Components) != 2 {
		t.Errorf("reply = %+v, want the prompt with the menu and the buttons", msg)
	}
}

// With a group, the public reply shows its first case with its picture, for
// the user who used the command.
func TestAlgorithmsGroup(t *testing.T) {
	images, _ := catalog.Preload(t.Context(), everyPicture{})
	rr := route(t, pll(images), `[{"name": "arg", "type": 3, "value": "edges-only"}]`)
	rr.wantCalls(t, "callback 4")
	msg := rr.callbacks[0].Data
	e := wantEmbed(t, msg)
	if e.Title != "PLL Algorithms: Edges Only" || len(e.Fields) != 1 || e.Fields[0].Name != "PLL H" {
		t.Errorf("embed = %+v, want PLL H of Edges Only", e)
	}
	if len(msg.Files) != 1 || msg.Files[0].Name != "H.png" || string(msg.Files[0].Data) != "pll/H.png" {
		t.Errorf("files = %+v, want H.png", msg.Files)
	}
	row := msg.Components[1].(discord.ActionRowRequest)
	if next := row.Components[1].(discord.ButtonRequest); next.CustomID != "alg/pll/500/edges-only/0/next" {
		t.Errorf("Next = %s, want the test user's", next.CustomID)
	}
}

// With no pictures loaded, the reply is text only.
func TestAlgorithmsTextOnly(t *testing.T) {
	rr := route(t, oll(catalog.Images{}), `[{"name": "arg", "type": 3, "value": "cross"}]`)
	rr.wantCalls(t, "callback 4")
	msg := rr.callbacks[0].Data
	if e := wantEmbed(t, msg); e.Image != nil || len(msg.Files) != 0 || e.Fields[0].Name != "OLL 21" {
		t.Errorf("reply = %+v, want OLL 21 with no picture", msg)
	}
}

// A group Discord shouldn't send, from an older registration, gets the
// router's error reply.
func TestAlgorithmsUnknownGroup(t *testing.T) {
	rr := route(t, oll(catalog.Images{}), `[{"name": "arg", "type": 3, "value": "Cross"}]`)
	rr.wantCalls(t, "callback 4")
	if d := rr.callbacks[0].Data; d.Content != embed.CommandFailed || d.Flags&discord.MessageFlagEphemeral == 0 {
		t.Errorf("reply = %+v, want the private error", d)
	}
}
