package usecase

import (
	"slices"
	"testing"

	"cubecrafter/app/domain/puzzle"
	"cubecrafter/app/domain/solve"
)

func TestSolveHistoryUnknownUser(t *testing.T) {
	s := newFakeStore()
	got, err := NewSolveHistory(s, s).Execute(t.Context(), 500, puzzle.Cube3)
	if err != nil {
		t.Fatal(err)
	}
	if got.Registered || got.Attempts != nil || got.Ao5 != nil || got.Ao12 != nil {
		t.Errorf("result = %+v, want empty and not registered", got)
	}
	if !slices.Equal(s.calls, []string{"GetUser"}) {
		t.Errorf("calls = %v, want only GetUser", s.calls)
	}
}

func TestSolveHistory(t *testing.T) {
	tests := []struct {
		name       string
		solves     int // solves of 10.00, 11.00, … seconds, oldest first
		wantShown  int
		wantNewest float64
		wantAo5    string // "" for no average
		wantAo12   string
	}{
		{name: "none", solves: 0, wantShown: 0},
		{name: "too few for an Ao5", solves: 4, wantShown: 4, wantNewest: 13},
		// 14 13 12 11 10: drop 14 and 10, the mean of 13 12 11 is 12.
		{name: "an Ao5", solves: 5, wantShown: 5, wantNewest: 14, wantAo5: "12s"},
		// The latest 12 are 21 down to 10: drop 21 and 10, the mean of 11–20 is 15.5.
		{name: "an Ao12", solves: 12, wantShown: 12, wantNewest: 21, wantAo5: "19s", wantAo12: "15.5s"},
		// Only the latest 15 (25 down to 11) are shown, and both averages
		// come from the latest solves, not the oldest: Ao5 of 25–21 is 23,
		// Ao12 of 25–14 drops 25 and 14, the mean of 15–24 is 19.5.
		{name: "more than 15", solves: 16, wantShown: 15, wantNewest: 25, wantAo5: "23s", wantAo12: "19.5s"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := newFakeStore()
			u := s.addUser(500, "cuber")
			for i := range tt.solves {
				s.addSolve(u.ID, puzzle.Cube3, 10+float64(i), solve.PenaltyNone)
			}
			s.addSolve(u.ID, puzzle.Cube4, 5, solve.PenaltyNone) // another puzzle: never shown

			got, err := NewSolveHistory(s, s).Execute(t.Context(), 500, puzzle.Cube3)
			if err != nil {
				t.Fatal(err)
			}
			if !got.Registered {
				t.Error("Registered = false, want true")
			}
			if len(got.Attempts) != tt.wantShown {
				t.Fatalf("%d attempts, want %d", len(got.Attempts), tt.wantShown)
			}
			if tt.wantShown > 0 && got.Attempts[0].Raw != secs(tt.wantNewest) {
				t.Errorf("first attempt = %v, want the newest, %vs", got.Attempts[0].Raw, tt.wantNewest)
			}
			if m := showMean(got.Ao5); m != tt.wantAo5 {
				t.Errorf("Ao5 = %q, want %q", m, tt.wantAo5)
			}
			if m := showMean(got.Ao12); m != tt.wantAo12 {
				t.Errorf("Ao12 = %q, want %q", m, tt.wantAo12)
			}
		})
	}
}

func TestSolveHistoryDNFAverage(t *testing.T) {
	s := newFakeStore()
	u := s.addUser(500, "cuber")
	for _, p := range []solve.Penalty{solve.PenaltyNone, solve.PenaltyDNF, solve.PenaltyNone, solve.PenaltyDNF, solve.PenaltyNone} {
		s.addSolve(u.ID, puzzle.Cube3, 10, p)
	}
	got, err := NewSolveHistory(s, s).Execute(t.Context(), 500, puzzle.Cube3)
	if err != nil {
		t.Fatal(err)
	}
	if got.Ao5 == nil || !got.Ao5.DNF {
		t.Errorf("Ao5 = %q, want a DNF average for two DNFs in five", showMean(got.Ao5))
	}
}

// showMean prints an average for a test: "" for none, "DNF", or its duration.
func showMean(m *solve.Mean) string {
	switch {
	case m == nil:
		return ""
	case m.DNF:
		return "DNF"
	}
	return m.Duration.String()
}
