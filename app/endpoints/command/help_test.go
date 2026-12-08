package command

import (
	"testing"

	"cubecrafter/app/endpoints/embed"
)

func TestHelp(t *testing.T) {
	e := runEmbedCommand(t, find(t, Deps{}, "help"))

	if e.Title != "Cube Crafter Help" || e.Color != embed.ColorBlue {
		t.Errorf("embed = %q color %#x, want \"Cube Crafter Help\" in blue", e.Title, e.Color)
	}
	if len(e.Fields) != 11 {
		t.Fatalf("embed has %d fields, want the Python bot's 11", len(e.Fields))
	}
	for _, f := range e.Fields {
		if f.Name == "" || f.Value == "" {
			t.Errorf("field %+v: Discord requires a name and a value", f)
		}
		if f.Inline {
			t.Errorf("field %q is inline, want every field on its own line", f.Name)
		}
	}
}
