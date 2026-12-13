package command

import (
	"testing"

	"cubecrafter/app/domain/puzzle"
	"cubecrafter/app/domain/solve"
	"cubecrafter/app/endpoints/embed"
	"cubecrafter/app/usecase"
)

func TestPersonalBestsNothingToShow(t *testing.T) {
	msg := run(t, personalBests(&fakePersonalBests{}), commandIn("personal_bests"))
	wantText(t, msg, embed.NoSolvesYet, true)

	uc := &fakePersonalBests{res: usecase.PersonalBestsResult{Registered: true}}
	msg = run(t, personalBests(uc), commandIn("personal_bests", strOpt("puzzle", "4x4")))
	wantText(t, msg, "No personal bests found for **4x4**.", true)
	if uc.gotPuzzle != puzzle.Cube4 {
		t.Errorf("use case got %v, want 4x4", uc.gotPuzzle)
	}
}

func TestPersonalBestsEmbed(t *testing.T) {
	uc := &fakePersonalBests{res: usecase.PersonalBestsResult{
		Registered: true,
		Bests:      solve.PersonalBests{Single: new(cs(950)), Ao12: new(cs(1234))},
	}}
	e := wantEmbed(t, run(t, personalBests(uc), commandIn("personal_bests")))

	if e.Title != "cuber's Personal Bests for 3x3" || e.Color != embed.ColorGold {
		t.Errorf("embed = %q color %#x, want \"cuber's Personal Bests for 3x3\" in gold", e.Title, e.Color)
	}
	want := [][2]string{{"Best Single", "9.50s"}, {"Best Ao5", "N/A"}, {"Best Ao12", "12.34s"}}
	if len(e.Fields) != len(want) {
		t.Fatalf("%d fields, want %d", len(e.Fields), len(want))
	}
	for i, w := range want {
		if f := e.Fields[i]; f.Name != w[0] || f.Value != w[1] || f.Inline {
			t.Errorf("field %d = %+v, want %s: %s, not inline", i, f, w[0], w[1])
		}
	}
}
