package command

import (
	"testing"
	"time"

	"cubecrafter/app/domain/puzzle"
	"cubecrafter/app/domain/solve"
	"cubecrafter/app/endpoints/embed"
	"cubecrafter/app/usecase"
)

func TestPersonalBestsNothingToShow(t *testing.T) {
	msg := run(t, personalBests(&fakePersonalBests{}, nil), commandIn("personal_bests"))
	wantText(t, msg, embed.NoSolvesYet, true)

	uc := &fakePersonalBests{res: usecase.PersonalBestsResult{Registered: true}}
	msg = run(t, personalBests(uc, nil), commandIn("personal_bests", strOpt("puzzle", "4x4")))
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
	e := wantEmbed(t, run(t, personalBests(uc, nil), commandIn("personal_bests")))

	if e.Title != "cuber's Personal Bests for 3x3" || e.Color != embed.ColorGold {
		t.Errorf("embed = %q color %#x, want \"cuber's Personal Bests for 3x3\" in gold", e.Title, e.Color)
	}
	want := [][2]string{{"Best Single", "9.50s"}, {"Best Ao5", "N/A"}, {"Best Ao12", "12.34s"},
		{"Level", "**Sub-15** · 0.35s to go to sub-12"}}
	if len(e.Fields) != len(want) {
		t.Fatalf("%d fields, want %d", len(e.Fields), len(want))
	}
	for i, w := range want {
		if f := e.Fields[i]; f.Name != w[0] || f.Value != w[1] || f.Inline {
			t.Errorf("field %d = %+v, want %s: %s, not inline", i, f, w[0], w[1])
		}
	}
}

func TestPersonalBestsLevel(t *testing.T) {
	tests := []struct {
		name string
		ao12 *time.Duration
		want string
	}{
		{"no Ao12", nil, "No level yet · you need an Ao12 (12 solves in a row, at most one DNF)"},
		{"over a minute", new(cs(6420)), "No level yet · 4.21s to go to sub-60"},
		{"on a barrier", new(cs(2000)), "**Sub-25** · 0.01s to go to sub-20"},
		{"the fastest level", new(cs(480)), "**Sub-5** · the top level"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			uc := &fakePersonalBests{res: usecase.PersonalBestsResult{Registered: true, Bests: solve.PersonalBests{Single: new(cs(450)), Ao12: tt.ao12}}}
			e := wantEmbed(t, run(t, personalBests(uc, nil), commandIn("personal_bests")))
			if f := e.Fields[len(e.Fields)-1]; f.Name != "Level" || f.Value != tt.want {
				t.Errorf("last field = %+v, want Level: %s", f, tt.want)
			}
		})
	}
}

// Only the 3x3 has levels.
func TestPersonalBestsOtherPuzzle(t *testing.T) {
	uc := &fakePersonalBests{res: usecase.PersonalBestsResult{Registered: true, Bests: solve.PersonalBests{Ao12: new(cs(5000))}}}
	e := wantEmbed(t, run(t, personalBests(uc, nil), commandIn("personal_bests", strOpt("puzzle", "4x4"))))
	if len(e.Fields) != 3 {
		t.Errorf("fields = %+v, want the three bests and no level", e.Fields)
	}
}
