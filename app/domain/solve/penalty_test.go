package solve

import (
	"errors"
	"testing"
)

func TestPenaltyString(t *testing.T) {
	tests := []struct {
		p    Penalty
		want string
	}{
		{PenaltyNone, "Completed"},
		{PenaltyPlus2, "+2"},
		{PenaltyDNF, "DNF"},
		{Penalty(3), "Penalty(3)"},
	}
	for _, tt := range tests {
		if got := tt.p.String(); got != tt.want {
			t.Errorf("Penalty(%d).String() = %q, want %q", uint8(tt.p), got, tt.want)
		}
	}
}

func TestParsePenalty(t *testing.T) {
	for _, p := range []Penalty{PenaltyNone, PenaltyPlus2, PenaltyDNF} {
		got, err := ParsePenalty(p.String())
		if err != nil || got != p {
			t.Errorf("ParsePenalty(%q) = %v, %v; want %v", p.String(), got, err, p)
		}
	}
	// Strict: the column is NOT NULL and holds exactly the three strings.
	for _, s := range []string{"", "completed", "dnf", "+2 ", "Penalty(3)"} {
		if _, err := ParsePenalty(s); !errors.Is(err, ErrUnknownPenalty) {
			t.Errorf("ParsePenalty(%q) error = %v, want ErrUnknownPenalty", s, err)
		}
	}
}
