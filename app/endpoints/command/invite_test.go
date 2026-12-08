package command

import (
	"strings"
	"testing"

	"cubecrafter/app/endpoints/embed"
)

func TestInvite(t *testing.T) {
	e := runEmbedCommand(t, find(t, Deps{AppID: 1197268536918278236}, "invite"))

	if e.Title != "Invite Cube Crafter to Your Server!" || e.Color != embed.ColorGreen {
		t.Errorf("embed = %q color %#x, want the invite title in green", e.Title, e.Color)
	}
	const link = "(https://discord.com/oauth2/authorize?client_id=1197268536918278236)"
	if !strings.Contains(e.Description, link) {
		t.Errorf("description = %q, want the invite link %s", e.Description, link)
	}
}
