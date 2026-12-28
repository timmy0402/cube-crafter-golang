package component

import (
	"context"
	"encoding/json/v2"
	"errors"
	"math"
	"strconv"
	"strings"
	"testing"

	"cubecrafter/app/adapter/discord"
	"cubecrafter/app/catalog"
	"cubecrafter/app/endpoints/embed"
)

// pictureSource gives every picture as its own key, except those in missing.
type pictureSource struct{ missing map[string]bool }

func (p pictureSource) GetObject(_ context.Context, key string) ([]byte, error) {
	if p.missing[key] {
		return nil, errors.New("404 NoSuchKey")
	}
	return []byte(key), nil
}

// algorithmImages are every case's picture except those of these keys.
func algorithmImages(t *testing.T, missing ...string) catalog.Images {
	t.Helper()
	src := pictureSource{missing: make(map[string]bool)}
	for _, k := range missing {
		src.missing[k] = true
	}
	im, _ := catalog.Preload(t.Context(), src)
	return im
}

// algPage checks that msg shows case id, page i of n, of group in set s,
// with its picture when withPicture is set, and returns its Back and Next.
func algPage(t *testing.T, msg discord.MessageRequest, s catalog.Set, group, id string, i, n int, withPicture bool) (back, next discord.ButtonRequest) {
	t.Helper()
	if len(msg.Embeds) != 1 {
		t.Fatalf("%d embeds, want 1", len(msg.Embeds))
	}
	e := msg.Embeds[0]
	if want := s.Name() + " Algorithms: " + group; e.Title != want {
		t.Errorf("title %q, want %q", e.Title, want)
	}
	if len(e.Fields) != 1 || e.Fields[0].Name != s.Name()+" "+id || e.Fields[0].Value == "" {
		t.Errorf("fields %+v, want %s %s with its moves", e.Fields, s.Name(), id)
	}
	if want := "Algorithm " + strconv.Itoa(i) + "/" + strconv.Itoa(n); e.Footer == nil || e.Footer.Text != want {
		t.Errorf("footer %+v, want %q", e.Footer, want)
	}
	if withPicture {
		file := id + ".png"
		if len(msg.Files) != 1 || msg.Files[0].Name != file || string(msg.Files[0].Data) != catalog.ObjectKey(s, id) {
			t.Errorf("files %+v, want %s with its picture", msg.Files, file)
		}
		if e.Image == nil || e.Image.URL != "attachment://"+file {
			t.Errorf("embed image %+v, want attachment://%s", e.Image, file)
		}
	} else if len(msg.Files) != 0 || e.Image != nil {
		t.Errorf("files %+v and image %+v, want no picture", msg.Files, e.Image)
	}
	return algButtons(t, msg)
}

// algButtons checks the two rows, the group menu then Back and Next, and
// returns the buttons.
func algButtons(t *testing.T, msg discord.MessageRequest) (back, next discord.ButtonRequest) {
	t.Helper()
	if len(msg.Components) != 2 {
		t.Fatalf("%d component rows, want 2", len(msg.Components))
	}
	menuRow, _ := msg.Components[0].(discord.ActionRowRequest)
	if len(menuRow.Components) != 1 {
		t.Fatalf("first row %+v, want the group menu", menuRow)
	}
	if _, ok := menuRow.Components[0].(discord.StringSelectRequest); !ok {
		t.Fatalf("first row holds %T, want the group menu", menuRow.Components[0])
	}
	row, _ := msg.Components[1].(discord.ActionRowRequest)
	if len(row.Components) != 2 {
		t.Fatalf("second row %+v, want Back and Next", row)
	}
	back, _ = row.Components[0].(discord.ButtonRequest)
	next, _ = row.Components[1].(discord.ButtonRequest)
	if back.Label != "Back" || next.Label != "Next" {
		t.Fatalf("buttons %q and %q, want Back and Next", back.Label, next.Label)
	}
	return back, next
}

// Choosing a group shows its first case, with its picture.
func TestAlgorithmMenu(t *testing.T) {
	h := newHarness(t, Deps{Algorithms: algorithmImages(t)})
	msg := h.choose("alg/oll/500", "knight-move-shape", ownerID).update(t)

	back, next := algPage(t, msg, catalog.OLL, "Knight Move Shape", "13", 1, 4, true)
	if !back.Disabled || back.CustomID != "alg/oll/500/knight-move-shape/0/back" {
		t.Errorf("Back = %+v, want disabled on the first page", back)
	}
	if next.Disabled || next.CustomID != "alg/oll/500/knight-move-shape/0/next" {
		t.Errorf("Next = %+v, want it to move on from page 0", next)
	}
	menu := msg.Components[0].(discord.ActionRowRequest).Components[0].(discord.StringSelectRequest)
	if menu.CustomID != "alg/oll/500" || len(menu.Options) != 15 || menu.Placeholder != embed.AlgorithmGroupPlaceholder {
		t.Errorf("menu = %s with %d options, want alg/oll/500 with all 15 OLL groups", menu.CustomID, len(menu.Options))
	}
	if msg.Attachments != nil {
		t.Errorf("attachments %+v, want them left to the client, which lists the new file", msg.Attachments)
	}
}

func TestAlgorithmPaging(t *testing.T) {
	tests := []struct {
		name             string
		customID         string
		id               string
		page             int
		backOff, nextOff bool
	}{
		{"next from the first", "alg/oll/500/knight-move-shape/0/next", "14", 2, false, false},
		{"next to the last", "alg/oll/500/knight-move-shape/2/next", "16", 4, false, true},
		{"back to the first", "alg/oll/500/knight-move-shape/1/back", "13", 1, true, false},
		{"back from the last", "alg/oll/500/knight-move-shape/3/back", "15", 3, false, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := newHarness(t, Deps{Algorithms: algorithmImages(t)})
			msg := h.click(tt.customID, ownerID, "tok").update(t)
			back, next := algPage(t, msg, catalog.OLL, "Knight Move Shape", tt.id, tt.page, 4, true)
			if back.Disabled != tt.backOff || next.Disabled != tt.nextOff {
				t.Errorf("Back disabled %v, Next disabled %v; want %v, %v", back.Disabled, next.Disabled, tt.backOff, tt.nextOff)
			}
			if want := "alg/oll/500/knight-move-shape/" + strconv.Itoa(tt.page-1) + "/next"; next.CustomID != want {
				t.Errorf("Next = %s, want %s", next.CustomID, want)
			}
		})
	}
}

// A click from a page the message has already left changes nothing.
func TestAlgorithmStaleClick(t *testing.T) {
	h := newHarness(t, Deps{Algorithms: algorithmImages(t)})
	for _, id := range []string{"alg/oll/500/knight-move-shape/3/next", "alg/oll/500/knight-move-shape/0/back", "alg/pll/500/edges-only/9/next"} {
		h.click(id, ownerID, "tok").wantCalls(t, "callback 6")
	}
}

// Only the user who used the command may page or choose.
func TestAlgorithmNotOwner(t *testing.T) {
	h := newHarness(t, Deps{Algorithms: algorithmImages(t)})
	h.click("alg/oll/500/dot/0/next", otherID, "tok").ephemeral(t, embed.AlgorithmNotYours)
	h.choose("alg/pll/500", "edges-only", otherID).ephemeral(t, embed.AlgorithmNotYours)
}

func TestAlgorithmUnknownComponent(t *testing.T) {
	h := newHarness(t, Deps{Algorithms: algorithmImages(t)})
	for _, id := range []string{
		"alg/zbll/500/dot/0/next",
		"alg/f2l/500/dot/0/next", // a set with no guide
		"alg/oll/someone/dot/0/next",
		"alg/oll/500/no-such-group/0/next",
		"alg/oll/500/edges-only/0/next", // a PLL group among OLL's
		"alg/oll/500/dot/one/next",
		"alg/oll/500/dot/0/up",
	} {
		t.Run(id, func(t *testing.T) {
			h.click(id, ownerID, "tok").ephemeral(t, embed.UnknownComponent)
		})
	}
	h.choose("alg/oll/500", "no-such-group", ownerID).ephemeral(t, embed.UnknownComponent)
	h.choose("alg/zbll/500", "dot", ownerID).ephemeral(t, embed.UnknownComponent)
	h.choose("alg/f2l/500", "dot", otherID).ephemeral(t, embed.UnknownComponent)
}

// A page whose picture didn't load sends attachments: [], so the previous
// page's picture doesn't stay on the message.
func TestAlgorithmPageWithoutPicture(t *testing.T) {
	h := newHarness(t, Deps{Algorithms: algorithmImages(t, "oll/14.png")})
	s := h.click("alg/oll/500/knight-move-shape/0/next", ownerID, "tok")
	msg := s.update(t)
	algPage(t, msg, catalog.OLL, "Knight Move Shape", "14", 2, 4, false)
	if msg.Attachments == nil || len(msg.Attachments) != 0 {
		t.Errorf("attachments %+v, want an empty list", msg.Attachments)
	}
	body, err := json.Marshal(s.callbacks[0])
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(body), `"attachments":[]`) {
		t.Errorf("callback JSON %s, want attachments: []", body)
	}
}

// With no pictures at all, every page is text only.
func TestAlgorithmTextOnly(t *testing.T) {
	h := newHarness(t, Deps{})
	msg := h.choose("alg/pll/500", "edges-only", ownerID).update(t)
	algPage(t, msg, catalog.PLL, "Edges Only", "H", 1, 4, false)
}

// Before a group is chosen, the prompt shows with both buttons disabled.
func TestAlgorithmViewNoGroup(t *testing.T) {
	msg := AlgorithmView(catalog.OLL, ownerID, catalog.Group{}, 0, algorithmImages(t))
	if len(msg.Embeds) != 1 || msg.Embeds[0].Title != embed.NoAlgorithmSelected().Title || len(msg.Files) != 0 {
		t.Errorf("message %+v, want only the prompt", msg)
	}
	back, next := algButtons(t, msg)
	if !back.Disabled || !next.Disabled || back.CustomID != "alg/oll/500/none/0/back" || next.CustomID != "alg/oll/500/none/0/next" {
		t.Errorf("Back %+v, Next %+v, want both disabled", back, next)
	}
}

// Every custom ID fits Discord's 100 characters, for the longest owner ID,
// and the components of one message never share one.
func TestAlgorithmCustomIDs(t *testing.T) {
	const owner = math.MaxInt64
	for _, s := range catalog.Sets {
		for _, g := range catalog.Groups(s) {
			for page := range g.Cases {
				msg := AlgorithmView(s, owner, g, page, catalog.Images{})
				back, next := algButtons(t, msg)
				menu := msg.Components[0].(discord.ActionRowRequest).Components[0].(discord.StringSelectRequest)
				for _, id := range []string{menu.CustomID, back.CustomID, next.CustomID} {
					if len(id) > 100 {
						t.Errorf("custom ID %q is %d characters, want at most 100", id, len(id))
					}
				}
				if menu.CustomID == back.CustomID || back.CustomID == next.CustomID {
					t.Errorf("%s %s page %d: two components share a custom ID", s.Name(), g.Name, page)
				}
			}
		}
	}
}
