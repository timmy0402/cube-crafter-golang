package solve

import (
	"slices"
	"testing"
	"time"
)

func TestBestsFrom(t *testing.T) {
	tests := []struct {
		name              string
		history           []Attempt // newest first
		single, ao5, ao12 *time.Duration
	}{
		// Basic cases.
		{"bests from history", times(10, 9, 11, 12, 13), new(secs(9)), new(secs(11)), nil},
		{"a DNF is no single and is dropped from the ao5", []Attempt{done(10), dnf(), done(11), done(12), done(13)},
			new(secs(10)), new(secs(12)), nil},
		{"only DNFs set nothing", []Attempt{dnf()}, nil, nil, nil},

		// Edge cases.
		{"no history", nil, nil, nil, nil},
		{"fewer than 5 solves", times(10, 9), new(secs(9)), nil, nil},
		{"a +2 counts as raw + 2", []Attempt{plus2At(8.50), done(10)}, new(secs(10)), nil, nil},
		// Windows: DNF average, then 12, then 11.
		{"a DNF window is skipped and the others count", []Attempt{dnf(), dnf(), done(10), done(11), done(12), done(13), done(9)},
			new(secs(9)), new(secs(11)), nil},
		{"the best window needn't be the latest", times(20, 20, 20, 20, 20, 8, 8, 8, 8, 8), new(secs(8)), new(secs(8)), nil},
		{"exactly 12 solves", times(1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12), new(secs(1)), new(secs(3)), new(secs(6.5))},
		{"two DNFs make the only ao12 a DNF", []Attempt{dnf(), done(10), done(11), done(12), done(13), done(14),
			done(15), done(16), done(17), done(18), done(19), dnf()}, new(secs(10)), new(secs(12)), nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// The bests don't depend on the order, so the reversed history,
			// oldest first, must give the same result.
			oldestFirst := slices.Clone(tt.history)
			slices.Reverse(oldestFirst)
			for _, h := range [][]Attempt{tt.history, oldestFirst} {
				got := BestsFrom(h)
				if show(got.Single) != show(tt.single) || show(got.Ao5) != show(tt.ao5) || show(got.Ao12) != show(tt.ao12) {
					t.Errorf("BestsFrom(%d attempts) = single %s, ao5 %s, ao12 %s; want %s, %s, %s", len(h),
						show(got.Single), show(got.Ao5), show(got.Ao12), show(tt.single), show(tt.ao5), show(tt.ao12))
				}
			}
		})
	}
}
