package command

import (
	"regexp"
	"strings"
	"testing"
	"unicode/utf8"

	"cubecrafter/app/adapter/discord"
)

// commandName is Discord's rule for a slash command name, minus the
// Devanagari and Thai scripts that no command here uses.
var commandName = regexp.MustCompile(`^[-_\p{L}\p{N}]{1,32}$`)

func TestAllDefinitionsAreValid(t *testing.T) {
	cmds := All(Deps{AppID: 1})
	if len(cmds) == 0 {
		t.Fatal("All returned no commands")
	}
	seen := make(map[string]bool)
	for _, c := range cmds {
		d := c.Definition
		if !commandName.MatchString(d.Name) || d.Name != strings.ToLower(d.Name) {
			t.Errorf("%q: not a valid lowercase command name", d.Name)
		}
		if n := utf8.RuneCountInString(d.Description); n < 1 || n > 100 {
			t.Errorf("%q: description is %d characters, want 1-100", d.Name, n)
		}
		if d.Type != discord.CommandChatInput {
			t.Errorf("%q: type %d, want a slash command", d.Name, d.Type)
		}
		if c.Handler == nil {
			t.Errorf("%q: no handler", d.Name)
		}
		if seen[d.Name] {
			t.Errorf("%q: defined twice", d.Name)
		}
		seen[d.Name] = true
		checkOptions(t, d.Name, d.Options)
	}
}

// checkOptions checks a command's options against Discord's rules: at most 25,
// valid lowercase unique names, a description of 1-100 characters, required
// options before optional ones, and at most 25 choices with 1-100 character
// labels.
func checkOptions(t *testing.T, command string, opts []discord.CommandOptionRequest) {
	t.Helper()
	if len(opts) > 25 {
		t.Errorf("%q: %d options, want at most 25", command, len(opts))
	}
	seen := make(map[string]bool)
	optional := false
	for _, o := range opts {
		where := command + " " + o.Name
		if !commandName.MatchString(o.Name) || o.Name != strings.ToLower(o.Name) {
			t.Errorf("%q: not a valid lowercase option name", where)
		}
		if seen[o.Name] {
			t.Errorf("%q: option defined twice", where)
		}
		seen[o.Name] = true
		if n := utf8.RuneCountInString(o.Description); n < 1 || n > 100 {
			t.Errorf("%q: description is %d characters, want 1-100", where, n)
		}
		if o.Required && optional {
			t.Errorf("%q: required option after an optional one", where)
		}
		optional = optional || !o.Required
		if len(o.Choices) > 25 {
			t.Errorf("%q: %d choices, want at most 25", where, len(o.Choices))
		}
		for _, c := range o.Choices {
			if n := utf8.RuneCountInString(c.Name); n < 1 || n > 100 {
				t.Errorf("%q: choice label %q is %d characters, want 1-100", where, c.Name, n)
			}
		}
	}
}

func TestDefinitions(t *testing.T) {
	cmds := All(Deps{AppID: 1})
	defs := Definitions(cmds)
	if len(defs) != len(cmds) {
		t.Fatalf("Definitions returned %d, want %d", len(defs), len(cmds))
	}
	for i := range cmds {
		if defs[i].Name != cmds[i].Definition.Name {
			t.Errorf("Definitions[%d] = %q, want %q", i, defs[i].Name, cmds[i].Definition.Name)
		}
	}
}

// find returns the command with this name from All.
func find(t *testing.T, deps Deps, name string) Command {
	t.Helper()
	for _, c := range All(deps) {
		if c.Definition.Name == name {
			return c
		}
	}
	t.Fatalf("no command %q in All", name)
	return Command{}
}

// runEmbedCommand runs the handler of a command that replies with one public
// embed, and returns that embed.
func runEmbedCommand(t *testing.T, c Command) discord.EmbedRequest {
	t.Helper()
	reply, err := c.Handler(t.Context(), &discord.Interaction{Type: discord.InteractionApplicationCommand})
	if err != nil {
		t.Fatal(err)
	}
	if reply == nil || reply.Type != discord.CallbackChannelMessage || reply.Data == nil {
		t.Fatalf("reply = %+v, want a channel message", reply)
	}
	if reply.Data.Flags&discord.MessageFlagEphemeral != 0 {
		t.Fatal("reply is ephemeral, want it public")
	}
	if len(reply.Data.Embeds) != 1 {
		t.Fatalf("reply has %d embeds, want 1", len(reply.Data.Embeds))
	}
	return reply.Data.Embeds[0]
}
