package embed

import (
	"testing"
	"time"

	"cubecrafter/app/domain/solve"
)

func cs(n int64) time.Duration { return time.Duration(n) * solve.Centisecond }

func TestSeconds(t *testing.T) {
	tests := []struct {
		d    time.Duration
		want string
	}{
		{0, "0.00s"},
		{cs(5), "0.05s"},
		{cs(1234), "12.34s"},
		{cs(1200), "12.00s"},
		{cs(7523), "75.23s"}, // over a minute, still in seconds
		{cs(60000), "600.00s"},
	}
	for _, tt := range tests {
		if got := Seconds(tt.d); got != tt.want {
			t.Errorf("Seconds(%v) = %q, want %q", tt.d, got, tt.want)
		}
	}
}

func TestMean(t *testing.T) {
	if got := Mean(solve.Mean{Duration: cs(1150)}); got != "11.50s" {
		t.Errorf("Mean(11.5s) = %q, want 11.50s", got)
	}
	if got := Mean(solve.Mean{DNF: true}); got != "DNF" {
		t.Errorf("Mean(DNF) = %q, want DNF", got)
	}
}

// A +2 shows the time that counts, which is how the old timer stored it; a DNF
// shows the stopped time.
func TestAttemptTime(t *testing.T) {
	tests := []struct {
		a    solve.Attempt
		want string
	}{
		{solve.Attempt{Raw: cs(1234)}, "12.34s"},
		{solve.Attempt{Raw: cs(1234), Penalty: solve.PenaltyPlus2}, "14.34s (+2)"},
		{solve.Attempt{Raw: cs(1234), Penalty: solve.PenaltyDNF}, "12.34s (DNF)"},
	}
	for _, tt := range tests {
		if got := attemptTime(tt.a); got != tt.want {
			t.Errorf("attemptTime(%v %v) = %q, want %q", tt.a.Raw, tt.a.Penalty, got, tt.want)
		}
	}
}

func TestAdjusted(t *testing.T) {
	before := solve.Attempt{Raw: cs(1234)}
	if got, want := Adjusted(42, before, solve.Attempt{Raw: cs(1234), Penalty: solve.PenaltyPlus2}),
		"Successfully adjusted time `42`: 12.34s -> 14.34s (+2)"; got != want {
		t.Errorf("Adjusted(+2) = %q, want %q", got, want)
	}
	if got, want := Adjusted(42, before, solve.Attempt{Raw: cs(1234), Penalty: solve.PenaltyDNF}),
		"Successfully adjusted time `42`: Marked as DNF"; got != want {
		t.Errorf("Adjusted(DNF) = %q, want %q", got, want)
	}
}
