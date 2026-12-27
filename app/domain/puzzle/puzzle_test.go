package puzzle

import (
	"errors"
	"slices"
	"testing"
)

func TestAll(t *testing.T) {
	var keys []string
	for _, p := range All() {
		keys = append(keys, p.Key())
	}
	want := []string{"2x2", "3x3", "4x4", "5x5", "6x6", "7x7", "PYRA", "SQ1", "MEGA", "SKEWB", "CLOCK", "FTO", "3x3OH", "3x3BLD"}
	if !slices.Equal(keys, want) {
		t.Errorf("All() keys = %q, want %q", keys, want)
	}
}

func TestPuzzleInfo(t *testing.T) {
	tests := []struct {
		p           Puzzle
		key, name   string
		eventID     string
		sessionsCap int
		nxn         bool
	}{
		{Cube2, "2x2", "2x2", "222", 10, true},
		{Cube3, "3x3", "3x3", "333", 10, true},
		{Cube4, "4x4", "4x4", "444", 10, true},
		{Cube5, "5x5", "5x5", "555", 7, true},
		{Cube6, "6x6", "6x6", "666", 6, true},
		{Cube7, "7x7", "7x7", "777", 5, true},
		{Pyraminx, "PYRA", "pyraminx", "pyram", 0, false},
		{Square1, "SQ1", "square1", "sq1", 0, false},
		{Megaminx, "MEGA", "megaminx", "minx", 0, false},
		{Skewb, "SKEWB", "skewb", "skewb", 0, false},
		{Clock, "CLOCK", "clock", "clock", 0, false},
		{FTO, "FTO", "FTO", "fto", 0, false},
		{Cube3OH, "3x3OH", "3x3 one-handed", "333oh", 0, false},
		{Cube3BLD, "3x3BLD", "3x3 blindfolded", "333bf", 0, false},
	}
	if len(tests) != len(All()) {
		t.Fatalf("table has %d puzzles, All() has %d", len(tests), len(All()))
	}
	for _, tt := range tests {
		t.Run(tt.key, func(t *testing.T) {
			if tt.p.Key() != tt.key || tt.p.String() != tt.key {
				t.Errorf("Key() = %q, String() = %q, want %q", tt.p.Key(), tt.p.String(), tt.key)
			}
			if tt.p.Name() != tt.name {
				t.Errorf("Name() = %q, want %q", tt.p.Name(), tt.name)
			}
			if tt.p.EventID() != tt.eventID {
				t.Errorf("EventID() = %q, want %q", tt.p.EventID(), tt.eventID)
			}
			if tt.p.SessionsCap() != tt.sessionsCap {
				t.Errorf("SessionsCap() = %d, want %d", tt.p.SessionsCap(), tt.sessionsCap)
			}
			if tt.p.IsNxN() != tt.nxn {
				t.Errorf("IsNxN() = %v, want %v", tt.p.IsNxN(), tt.nxn)
			}
		})
	}
}

func TestParse(t *testing.T) {
	for _, p := range All() {
		got, err := Parse(p.Key())
		if err != nil || got != p {
			t.Errorf("Parse(%q) = %v, %v; want %v", p.Key(), got, err, p)
		}
	}
	// Keys are matched exactly: the display name and the event ID are
	// not keys.
	for _, key := range []string{"", "3X3", "333", "pyraminx", "Puzzle(0)"} {
		if _, err := Parse(key); !errors.Is(err, ErrUnknown) {
			t.Errorf("Parse(%q) error = %v, want ErrUnknown", key, err)
		}
	}
}

func TestInvalidPuzzle(t *testing.T) {
	for _, p := range []Puzzle{0, last + 1, 255} {
		if p.Key() != "" || p.Name() != "" || p.EventID() != "" || p.SessionsCap() != 0 || p.IsNxN() {
			t.Errorf("Puzzle(%d) has info, want none", uint8(p))
		}
	}
	if got := Puzzle(0).String(); got != "Puzzle(0)" {
		t.Errorf("Puzzle(0).String() = %q, want \"Puzzle(0)\"", got)
	}
}

func TestHasSolver(t *testing.T) {
	var solved []Puzzle
	for _, p := range All() {
		if p.HasSolver() {
			solved = append(solved, p)
		}
	}
	if want := []Puzzle{Cube2, Cube3, Pyraminx, Skewb}; !slices.Equal(solved, want) {
		t.Errorf("puzzles with a solver = %v, want %v", solved, want)
	}
	if Puzzle(0).HasSolver() {
		t.Error("the zero Puzzle has a solver, want none")
	}
}

func TestCheckSessions(t *testing.T) {
	tests := []struct {
		name string
		p    Puzzle
		n    int
		want error // nil for allowed
	}{
		{"one", Cube3, 1, nil},
		{"at the cap", Cube3, 10, nil},
		{"over the cap", Cube3, 11, ErrTooManyScrambles},
		{"5x5 at its cap", Cube5, 7, nil},
		{"5x5 over its cap", Cube5, 8, ErrTooManyScrambles},
		{"7x7 at its cap", Cube7, 5, nil},
		{"7x7 over its cap", Cube7, 6, ErrTooManyScrambles},
		{"zero", Cube2, 0, ErrTooFewScrambles},
		{"negative", Cube2, -1, ErrTooFewScrambles},
		{"not offered", Pyraminx, 1, ErrNoSessions},
		{"not offered, too many too", Megaminx, 50, ErrNoSessions},
		{"invalid puzzle", 0, 1, ErrNoSessions},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := tt.p.CheckSessions(tt.n)
			if tt.want == nil {
				if err != nil {
					t.Fatalf("CheckSessions(%d) = %v, want nil", tt.n, err)
				}
				return
			}
			if !errors.Is(err, tt.want) {
				t.Fatalf("CheckSessions(%d) = %v, want %v", tt.n, err, tt.want)
			}
		})
	}
}

func TestMaxSessionsCap(t *testing.T) {
	if got := MaxSessionsCap(); got != 10 {
		t.Errorf("MaxSessionsCap() = %d, want 10", got)
	}
}
