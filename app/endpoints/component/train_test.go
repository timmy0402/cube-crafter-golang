package component

import (
	"encoding/base64"
	"encoding/json/v2"
	"fmt"
	"math"
	"strings"
	"testing"

	"cubecrafter/app/adapter/discord"
	"cubecrafter/app/catalog"
	"cubecrafter/app/endpoints/embed"
	"cubecrafter/app/usecase"
)

// trainerCase is an answer for the case with this ID.
func trainerCase(id, moves string) usecase.TrainerCase {
	return usecase.TrainerCase{ID: id, Scramble: usecase.Scramble{
		Text:  moves,
		Image: base64.StdEncoding.EncodeToString([]byte("a png")),
	}}
}

// trainEdit returns the message that replaced /train's after a deferral.
func (s sent) trainEdit(t *testing.T) (msg discord.MessageRequest, e discord.EmbedRequest, buttons []discord.ButtonRequest) {
	t.Helper()
	s.wantCalls(t, "callback 6", "edit")
	msg = s.edits[0].msg
	if len(msg.Embeds) != 1 || len(msg.Components) != 1 {
		t.Fatalf("message = %+v, want one embed and one row", msg)
	}
	for _, c := range msg.Components[0].(discord.ActionRowRequest).Components {
		buttons = append(buttons, c.(discord.ButtonRequest))
	}
	return msg, msg.Embeds[0], buttons
}

// Show algorithm answers whoever clicks, privately: the case, its moves, and
// its picture where there is one.
func TestTrainShow(t *testing.T) {
	tests := []struct {
		id, title, moves, picture string
	}{
		{"train/show/pll/T", "PLL T", "R U R' U' R' F R2 U' R' U' R U R' F'", "T.png"},
		{"train/show/oll/21", "OLL 21", "R U2 R' U' R U R' U' R U' R'", "21.png"},
		{"train/show/f2l/4", "F2L 4", "R U R'", ""},
	}
	for _, tt := range tests {
		t.Run(tt.title, func(t *testing.T) {
			h := newHarness(t, Deps{Algorithms: algorithmImages(t)})
			s := h.click(tt.id, otherID, "tok")
			s.wantCalls(t, "callback 4")
			msg := s.callbacks[0].Data
			if msg.Flags&discord.MessageFlagEphemeral == 0 || len(msg.Embeds) != 1 {
				t.Fatalf("reply = %+v, want one private embed", msg)
			}
			e := msg.Embeds[0]
			if e.Title != tt.title || e.Description != tt.moves || e.Footer == nil {
				t.Errorf("embed = %+v, want %s with %s and the note on U", e, tt.title, tt.moves)
			}
			if tt.picture == "" {
				if len(msg.Files) != 0 || e.Image != nil {
					t.Errorf("files %+v and image %+v, want no picture", msg.Files, e.Image)
				}
				return
			}
			if len(msg.Files) != 1 || msg.Files[0].Name != tt.picture || e.Image == nil || e.Image.URL != "attachment://"+tt.picture {
				t.Errorf("files %+v and image %+v, want %s", msg.Files, e.Image, tt.picture)
			}
		})
	}
}

// Next replaces the scramble with another, for the case the owner chose or for
// a random one, and keeps the choice in its own custom ID.
func TestTrainNext(t *testing.T) {
	tests := []struct{ id, wantCase, title, show string }{
		{"train/next/oll/500/random", "", "Your OLL Scramble", "train/show/oll/21"},
		{"train/next/oll/500/21", "21", "Your OLL 21 Scramble", "train/show/oll/21"},
	}
	for _, tt := range tests {
		t.Run(tt.id, func(t *testing.T) {
			uc := &fakeGetTrainerCase{res: trainerCase("21", "R U F2")}
			h := newHarness(t, Deps{GetTrainerCase: uc})
			msg, e, buttons := h.click(tt.id, ownerID, "tok").trainEdit(t)
			if uc.gotSet != "oll" || uc.gotCase != tt.wantCase {
				t.Errorf("asked for %q of %q, want %q of oll", uc.gotCase, uc.gotSet, tt.wantCase)
			}
			if e.Title != tt.title || e.Description != "R U F2" || len(msg.Files) != 1 {
				t.Errorf("message = %+v, want %q with the scramble and its picture", msg, tt.title)
			}
			if len(buttons) != 2 || buttons[0].CustomID != tt.show || buttons[1].CustomID != tt.id {
				t.Errorf("buttons = %+v, want %s and %s", buttons, tt.show, tt.id)
			}
		})
	}
}

// Someone else's Next is refused privately, before the deferral.
func TestTrainNextNotOwner(t *testing.T) {
	uc := &fakeGetTrainerCase{res: trainerCase("T", "R U F2")}
	h := newHarness(t, Deps{GetTrainerCase: uc})
	h.click("train/next/pll/500/T", otherID, "tok").ephemeral(t, embed.TrainNotYours)
	if uc.calls != 0 {
		t.Errorf("the Scrambler was asked %d times, want 0", uc.calls)
	}
}

// A Next that fails says so in the embed and removes the old picture. It stays,
// so that pressing it again can bring the next scramble, with no trace of the
// failure.
func TestTrainNextAfterFailure(t *testing.T) {
	const next = "train/next/pll/500/T"
	broken := trainerCase("T", "R U F2")
	broken.Scramble.Image = "not base64!"
	tests := []struct {
		name string
		uc   fakeGetTrainerCase
	}{
		{"the Scrambler is down", fakeGetTrainerCase{err: fmt.Errorf("scrambler: 503: %w", usecase.ErrScramblerUnavailable)}},
		{"a picture that can't be decoded", fakeGetTrainerCase{res: broken}},
		{"a case the bot doesn't know", fakeGetTrainerCase{res: trainerCase("Q", "R U F2")}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			uc := &tt.uc
			h := newHarness(t, Deps{GetTrainerCase: uc})
			msg, e, buttons := h.click(next, ownerID, "tok").trainEdit(t)
			if e.Description != embed.TrainFailed().Description || e.Image != nil {
				t.Errorf("embed = %+v, want the failure", e)
			}
			if len(buttons) != 1 || buttons[0].CustomID != next {
				t.Errorf("buttons = %+v, want only Next", buttons)
			}
			body, err := json.Marshal(msg)
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(string(body), `"attachments":[]`) || strings.Contains(string(body), `"content"`) {
				t.Errorf("edit JSON %s, want attachments: [] and no content", body)
			}

			uc.res, uc.err = trainerCase("T", "L D B2"), nil
			msg, e, buttons = h.click(next, ownerID, "tok").trainEdit(t)
			if e.Description != "L D B2" || len(msg.Files) != 1 || len(buttons) != 2 {
				t.Errorf("message = %+v, want the next scramble with both buttons", msg)
			}
		})
	}
}

func TestTrainUnknownComponent(t *testing.T) {
	h := newHarness(t, Deps{GetTrainerCase: &fakeGetTrainerCase{}})
	for _, id := range []string{
		"train/show/zbll/T",
		"train/show/pll/Q",
		"train/show/f2l/random",
		"train/next/zbll/500/random",
		"train/next/pll/someone/T",
		"train/next/pll/500/Q",
	} {
		t.Run(id, func(t *testing.T) {
			h.click(id, ownerID, "tok").ephemeral(t, embed.UnknownComponent)
		})
	}
}

// Every custom ID fits Discord's 100 characters, for the longest owner ID.
func TestTrainCustomIDs(t *testing.T) {
	for _, s := range catalog.TrainerSets {
		for _, id := range append(catalog.CaseIDs(s), "") {
			for _, customID := range []string{trainShowID(s, id), trainNextID(s, math.MaxInt64, id)} {
				if len(customID) > 100 {
					t.Errorf("custom ID %q is %d characters, want at most 100", customID, len(customID))
				}
			}
		}
	}
}
