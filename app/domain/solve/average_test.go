package solve

import (
	"slices"
	"testing"
)

func TestAverageOf(t *testing.T) {
	tests := []struct {
		name     string
		attempts []Attempt
		n        int
		want     Mean
		wantOK   bool
	}{
		// The WCA averaging rules.
		{"fewer than n attempts", times(10, 12, 11), 5, Mean{}, false},
		{"no attempts", nil, 5, Mean{}, false},
		{"a single attempt", times(10), 5, Mean{}, false},
		{"ao5", times(10, 12, 11, 9, 13), 5, Mean{Duration: secs(11)}, true},
		{"ao5 of identical times", times(8, 8, 8, 8, 8), 5, Mean{Duration: secs(8)}, true},
		// (10.50 + 11.33 + 12.78) / 3 = 11.5366…, rounded to 11.54.
		{"ao5 with decimals", times(10.50, 12.78, 11.33, 9.12, 14.01), 5, Mean{Duration: secs(11.54)}, true},
		{"ao12", times(10, 12, 11, 9, 13, 8, 14, 11.5, 10.5, 12.5, 9.5, 13.5), 12, Mean{Duration: secs(11.25)}, true},
		{"one DNF is dropped as the worst", []Attempt{done(10), dnf(), done(11), done(9), done(12)}, 5, Mean{Duration: secs(11)}, true},
		{"two DNFs make a DNF average", []Attempt{done(10), dnf(), dnf(), done(9), done(12)}, 5, Mean{DNF: true}, true},
		{"all DNFs", []Attempt{dnf(), dnf(), dnf(), dnf(), dnf()}, 5, Mean{DNF: true}, true},
		{"only the first n count", times(10, 12, 11, 9, 13, 1, 1), 5, Mean{Duration: secs(11)}, true},
		{"faster later times don't count", times(10, 12, 11, 9, 13, 0.5, 0.5), 5, Mean{Duration: secs(11)}, true},
		{"best and worst dropped", times(5, 10, 15, 20, 25), 5, Mean{Duration: secs(15)}, true},
		{"exactly n attempts", times(1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12), 12, Mean{Duration: secs(6.5)}, true},

		// Edge cases: small n, penalties and rounding.
		{"n of 2 leaves nothing to average", times(10, 11, 12), 2, Mean{}, false},
		{"n of 0", times(10, 11, 12), 0, Mean{}, false},
		{"a +2 counts as raw + 2", []Attempt{plus2At(9), done(10), done(12), done(13), done(14)}, 5, Mean{Duration: secs(12)}, true},
		{"a +2 and a DNF in one window", []Attempt{plus2At(9), dnf(), done(12), done(13), done(10)}, 5, Mean{Duration: secs(12)}, true},
		// 30.01 / 3 = 10.0033… and 30.02 / 3 = 10.0066…
		{"a third of a centisecond rounds down", times(9, 10, 10, 10.01, 11), 5, Mean{Duration: secs(10)}, true},
		{"two thirds of a centisecond round up", times(9, 10, 10.01, 10.01, 11), 5, Mean{Duration: secs(10.01)}, true},
		// The middle ten add up to 100.05, so the mean is exactly 10.005.
		{"half a centisecond rounds up", times(9, 10, 10, 10, 10, 10, 10, 10, 10, 10, 10.05, 11), 12, Mean{Duration: secs(10.01)}, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			in := slices.Clone(tt.attempts)
			got, ok := AverageOf(in, tt.n)
			if ok != tt.wantOK || got != tt.want {
				t.Errorf("AverageOf(n=%d) = %+v, %v; want %+v, %v", tt.n, got, ok, tt.want, tt.wantOK)
			}
			if !slices.Equal(in, tt.attempts) {
				t.Error("AverageOf changed its input")
			}
		})
	}
}
