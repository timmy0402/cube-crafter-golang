package solve

import (
	"errors"
	"testing"
	"time"
)

func TestNewAttempt(t *testing.T) {
	tests := []struct {
		name    string
		raw     time.Duration
		p       Penalty
		wantRaw time.Duration
		wantErr error
	}{
		{"truncates to centiseconds", 12349 * time.Millisecond, PenaltyNone, secs(12.34), nil},
		{"truncates, never rounds up", 9999 * time.Millisecond, PenaltyNone, secs(9.99), nil},
		{"keeps whole centiseconds", 10500 * time.Millisecond, PenaltyNone, secs(10.5), nil},
		{"zero", 0, PenaltyNone, 0, nil},
		{"keeps the penalty", 8 * time.Second, PenaltyPlus2, secs(8), nil},
		{"negative time", -time.Millisecond, PenaltyNone, 0, ErrNegativeTime},
		{"unknown penalty", 8 * time.Second, Penalty(3), 0, ErrUnknownPenalty},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := NewAttempt(tt.raw, tt.p)
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("NewAttempt(%v, %v) error = %v, want %v", tt.raw, tt.p, err, tt.wantErr)
			}
			if err != nil {
				return
			}
			want := Attempt{Raw: tt.wantRaw, Penalty: tt.p}
			if got != want {
				t.Errorf("NewAttempt(%v, %v) = %+v, want %+v", tt.raw, tt.p, got, want)
			}
		})
	}
}

func TestEffective(t *testing.T) {
	tests := []struct {
		a      Attempt
		want   time.Duration
		wantOK bool
	}{
		{done(10.5), secs(10.5), true},
		{plus2At(10.5), secs(12.5), true},
		{dnf(), 0, false},
	}
	for _, tt := range tests {
		got, ok := tt.a.Effective()
		if got != tt.want || ok != tt.wantOK {
			t.Errorf("%v.Effective() = %v, %v; want %v, %v", tt.a.Penalty, got, ok, tt.want, tt.wantOK)
		}
	}
}

func TestWithPlus2(t *testing.T) {
	tests := []struct {
		from    Penalty
		want    Penalty
		wantErr error
	}{
		{PenaltyNone, PenaltyPlus2, nil},
		{PenaltyPlus2, PenaltyPlus2, ErrAlreadyPlus2},
		{PenaltyDNF, PenaltyDNF, ErrPlus2OnDNF},
	}
	for _, tt := range tests {
		a := Attempt{ID: 7, Raw: secs(10), Penalty: tt.from}
		got, err := a.WithPlus2()
		if !errors.Is(err, tt.wantErr) {
			t.Errorf("WithPlus2 on %v: error = %v, want %v", tt.from, err, tt.wantErr)
		}
		if want := (Attempt{ID: 7, Raw: secs(10), Penalty: tt.want}); got != want {
			t.Errorf("WithPlus2 on %v = %+v, want %+v", tt.from, got, want)
		}
	}
}

func TestWithDNF(t *testing.T) {
	for _, from := range []Penalty{PenaltyNone, PenaltyPlus2, PenaltyDNF} {
		a := Attempt{ID: 7, Raw: secs(10), Penalty: from}
		// Raw is kept, so the time as stopped is still known.
		if got, want := a.WithDNF(), (Attempt{ID: 7, Raw: secs(10), Penalty: PenaltyDNF}); got != want {
			t.Errorf("WithDNF on %v = %+v, want %+v", from, got, want)
		}
	}
}
