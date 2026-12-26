package command

import (
	"fmt"
	"testing"

	"cubecrafter/app/adapter/discord"
	"cubecrafter/app/endpoints/embed"
	"cubecrafter/app/usecase"
)

// trainerT is the answer for PLL's T.
func trainerT() usecase.TrainerCase {
	return usecase.TrainerCase{ID: "T", Scramble: usecase.Scramble{Text: "R F' U2", Image: base64Of("a png")}}
}

// trainButtons returns the buttons of /train's single row.
func trainButtons(t *testing.T, msg discord.MessageRequest) []discord.ButtonRequest {
	t.Helper()
	if len(msg.Components) != 1 {
		t.Fatalf("%d component rows, want 1", len(msg.Components))
	}
	var buttons []discord.ButtonRequest
	for _, c := range msg.Components[0].(discord.ActionRowRequest).Components {
		buttons = append(buttons, c.(discord.ButtonRequest))
	}
	return buttons
}

func TestTrainDefinition(t *testing.T) {
	d := train(&fakeGetTrainerCase{}).Definition
	set := optionNamed(t, d, "set")
	want := []discord.OptionChoiceRequest{{Name: "PLL", Value: "pll"}, {Name: "OLL", Value: "oll"}, {Name: "F2L", Value: "f2l"}}
	if !set.Required || len(set.Choices) != len(want) {
		t.Fatalf("set = %+v, want it required, with the 3 sets", set)
	}
	for i, c := range set.Choices {
		if c != want[i] {
			t.Errorf("set choice %d = %+v, want %+v", i, c, want[i])
		}
	}
	// Free text: OLL's 57 cases don't fit in the 25 choices Discord allows.
	if c := optionNamed(t, d, "case"); c.Required || c.Type != discord.OptionString || c.Choices != nil {
		t.Errorf("case = %+v, want optional free text", c)
	}
}

// The scramble comes after a public deferral, with its picture and two buttons.
// A case the user chose is named; a random one is not.
func TestTrain(t *testing.T) {
	tests := []struct {
		name     string
		options  string
		wantCase string
		title    string
		next     string
	}{
		{"a random case", `[{"name": "set", "type": 3, "value": "pll"}]`, "", "Your PLL Scramble", "train/next/pll/500/random"},
		{"a chosen case, in any case", `[{"name": "set", "type": 3, "value": "pll"}, {"name": "case", "type": 3, "value": " t "}]`, "T", "Your PLL T Scramble", "train/next/pll/500/T"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			uc := &fakeGetTrainerCase{res: trainerT()}
			rr := route(t, train(uc), tt.options)
			rr.wantCalls(t, "callback 5", "edit")
			if uc.gotSet != "pll" || uc.gotCase != tt.wantCase {
				t.Errorf("asked for %q of %q, want %q of pll", uc.gotCase, uc.gotSet, tt.wantCase)
			}
			msg := rr.onlyEdit(t)
			e := wantEmbed(t, &msg)
			if e.Title != tt.title || e.Description != "R F' U2" {
				t.Errorf("embed = %q, %q; want %q with the scramble", e.Title, e.Description, tt.title)
			}
			if len(msg.Files) != 1 || string(msg.Files[0].Data) != "a png" || e.Image == nil || e.Image.URL != "attachment://"+msg.Files[0].Name {
				t.Errorf("files = %+v and image %+v, want the picture shown", msg.Files, e.Image)
			}
			b := trainButtons(t, msg)
			if len(b) != 2 || b[0].Label != embed.TrainShowLabel || b[0].CustomID != "train/show/pll/T" || b[1].Label != embed.TrainNextLabel || b[1].CustomID != tt.next {
				t.Errorf("buttons = %+v, want Show algorithm for T, and Next as %s", b, tt.next)
			}
		})
	}
}

// A case the set doesn't have is refused privately, before the deferral and
// without asking the Scrambler.
func TestTrainUnknownCase(t *testing.T) {
	tests := []struct{ set, id, want string }{
		{"oll", "58", "OLL has cases 1 to 57."},
		{"f2l", "T", "F2L has cases 1 to 41."},
		{"pll", "21", "PLL has cases Aa, Ab, E, F, Ga, Gb, Gc, Gd, H, Ja, Jb, Na, Nb, Ra, Rb, T, Ua, Ub, V, Y, Z."},
	}
	for _, tt := range tests {
		t.Run(tt.set, func(t *testing.T) {
			uc := &fakeGetTrainerCase{res: trainerT()}
			rr := route(t, train(uc), fmt.Sprintf(`[{"name": "set", "type": 3, "value": %q}, {"name": "case", "type": 3, "value": %q}]`, tt.set, tt.id))
			rr.wantCalls(t, "callback 4")
			wantText(t, rr.callbacks[0].Data, tt.want, true)
			if uc.calls != 0 {
				t.Errorf("the Scrambler was asked %d times, want 0", uc.calls)
			}
		})
	}
}

// When the Scrambler fails, the reply says so and offers Next, to try again.
func TestTrainScramblerDown(t *testing.T) {
	uc := &fakeGetTrainerCase{err: fmt.Errorf("scrambler: timeout: %w", usecase.ErrScramblerUnavailable)}
	rr := route(t, train(uc), `[{"name": "set", "type": 3, "value": "f2l"}]`)
	rr.wantCalls(t, "callback 5", "edit")
	msg := rr.onlyEdit(t)
	if e := wantEmbed(t, &msg); e.Description != embed.TrainFailed().Description || msg.Content != "" || len(msg.Files) != 0 {
		t.Errorf("reply = %+v, want only the failure", msg)
	}
	if b := trainButtons(t, msg); len(b) != 1 || b[0].CustomID != "train/next/f2l/500/random" {
		t.Errorf("buttons = %+v, want only Next", b)
	}
}
