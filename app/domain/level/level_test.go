package level

import (
	"slices"
	"testing"
	"time"

	"cubecrafter/app/domain/puzzle"
	"cubecrafter/app/domain/solve"
)

func cs(n int) time.Duration { return time.Duration(n) * solve.Centisecond }

func TestPuzzle(t *testing.T) {
	if Puzzle != puzzle.Cube3 {
		t.Errorf("Puzzle = %v, want 3x3", Puzzle)
	}
}

func TestOf(t *testing.T) {
	tests := []struct {
		name string
		ao12 *time.Duration
		want Level
	}{
		{"no Ao12", nil, 0},
		{"over a minute", new(cs(7523)), 0},
		{"exactly a minute", new(cs(6000)), 0},
		{"just under a minute", new(cs(5999)), 60},
		{"between two barriers", new(cs(2132)), 25},
		{"exactly 20 seconds is not sub-20", new(cs(2000)), 25},
		{"just under 20 seconds", new(cs(1999)), 20},
		{"just under 5 seconds", new(cs(499)), 5},
		{"faster than every barrier", new(cs(350)), 5},
	}
	for _, tt := range tests {
		if got := Of(tt.ao12); got != tt.want {
			t.Errorf("%s: Of = %d, want %d", tt.name, got, tt.want)
		}
	}
}

func TestNext(t *testing.T) {
	tests := []struct {
		l, want Level
		ok      bool
	}{
		{0, 60, true},
		{60, 45, true},
		{25, 20, true},
		{6, 5, true},
		{5, 0, false},
	}
	for _, tt := range tests {
		if got, ok := tt.l.Next(); got != tt.want || ok != tt.ok {
			t.Errorf("Level(%d).Next() = %d, %v; want %d, %v", tt.l, got, ok, tt.want, tt.ok)
		}
	}
}

// All is every level Next goes through, and a caller can't change it.
func TestAll(t *testing.T) {
	var want []Level
	for l, ok := Level(0).Next(); ok; l, ok = l.Next() {
		want = append(want, l)
	}
	got := All()
	if !slices.Equal(got, want) {
		t.Fatalf("All = %v, want %v", got, want)
	}
	got[0] = 1
	if again := All(); !slices.Equal(again, want) {
		t.Errorf("All after a caller changed its slice = %v, want %v", again, want)
	}
}

func TestBestOf(t *testing.T) {
	tests := []struct {
		name   string
		l      Level
		levels []Level
		want   Level
	}{
		{"its own level", 20, All(), 20},
		{"its own level is missing: the next slower one", 7, []Level{60, 30, 8, 6, 5}, 8},
		{"two missing", 6, []Level{60, 30, 8, 5}, 8},
		{"in any order", 7, []Level{5, 8, 60, 30}, 8},
		{"only faster ones left", 45, []Level{30, 20}, 0},
		{"none left", 20, nil, 0},
		{"no level yet", 0, All(), 0},
	}
	for _, tt := range tests {
		if got := tt.l.BestOf(slices.Values(tt.levels)); got != tt.want {
			t.Errorf("%s: Level(%d).BestOf(%v) = %d, want %d", tt.name, tt.l, tt.levels, got, tt.want)
		}
	}
}

// Taking the gap off an Ao12 reaches the level, and a centisecond less
// doesn't.
func TestGap(t *testing.T) {
	tests := []struct {
		l          Level
		ao12, want time.Duration
	}{
		{20, cs(2132), cs(133)},
		{20, cs(2000), cs(1)}, // on the barrier: not zero, since it isn't sub-20 yet
		{60, cs(6420), cs(421)},
	}
	for _, tt := range tests {
		got := tt.l.Gap(tt.ao12)
		if got != tt.want {
			t.Errorf("Level(%d).Gap(%v) = %v, want %v", tt.l, tt.ao12, got, tt.want)
		}
		if reached := Of(new(tt.ao12 - got)); reached != tt.l {
			t.Errorf("%v faster than %v is level %d, want %d", got, tt.ao12, reached, tt.l)
		}
		if short := Of(new(tt.ao12 - got + solve.Centisecond)); short == tt.l {
			t.Errorf("a centisecond less than the gap from %v already reaches %d", tt.ao12, tt.l)
		}
	}
}
