package reminder

import (
	"errors"
	"testing"
	"time"
	_ "time/tzdata" // the zone database, so DST rules don't depend on the machine

	"cubecrafter/app/domain/civil"
)

func mustParse(t *testing.T, hhmm, tz string) Schedule {
	t.Helper()
	s, err := ParseSchedule(hhmm, tz)
	if err != nil {
		t.Fatalf("ParseSchedule(%q, %q): %v", hhmm, tz, err)
	}
	return s
}

func utc(year int, month time.Month, day, hour, minute int) time.Time {
	return time.Date(year, month, day, hour, minute, 0, 0, time.UTC)
}

func date(year int, month time.Month, day int) civil.Date {
	return civil.Date{Year: year, Month: month, Day: day}
}

func TestParseSchedule(t *testing.T) {
	valid := []struct {
		hhmm, tz           string
		wantTime, wantZone string
	}{
		{"00:00", "UTC", "00:00", "UTC"},
		{"23:59", "America/New_York", "23:59", "America/New_York"},
		{" 09:00 ", " Asia/Tokyo ", "09:00", "Asia/Tokyo"}, // spaces from a modal are ignored
	}
	for _, tt := range valid {
		s := mustParse(t, tt.hhmm, tt.tz)
		if s.Time() != tt.wantTime || s.Timezone() != tt.wantZone {
			t.Errorf("ParseSchedule(%q, %q) = %s %s, want %s %s", tt.hhmm, tt.tz, s.Time(), s.Timezone(), tt.wantTime, tt.wantZone)
		}
	}

	invalid := []struct {
		hhmm, tz string
		want     error
	}{
		{"24:00", "UTC", ErrInvalidTime},
		{"9:00", "UTC", ErrInvalidTime}, // the hour needs two digits
		{"09:60", "UTC", ErrInvalidTime},
		{"0900", "UTC", ErrInvalidTime},
		{"09:00:00", "UTC", ErrInvalidTime},
		{"", "UTC", ErrInvalidTime},
		{"09:00", "Not/AZone", ErrInvalidTimezone},
		{"09:00", "", ErrInvalidTimezone},      // LoadLocation would take it as UTC
		{"09:00", "Local", ErrInvalidTimezone}, // LoadLocation would take it as the server's zone
		{"09:00", "../etc/passwd", ErrInvalidTimezone},
		{"9:00", "Not/AZone", ErrInvalidTime}, // the time is checked first
	}
	for _, tt := range invalid {
		if _, err := ParseSchedule(tt.hhmm, tt.tz); !errors.Is(err, tt.want) {
			t.Errorf("ParseSchedule(%q, %q) error = %v, want %v", tt.hhmm, tt.tz, err, tt.want)
		}
	}
}

func TestIsDue(t *testing.T) {
	newYork9 := mustParse(t, "09:00", "America/New_York") // EST is UTC-5 in December
	tests := []struct {
		name     string
		s        Schedule
		now      time.Time
		lastSent civil.Date
		want     bool
	}{
		{"before the time", newYork9, utc(2026, 12, 8, 13, 59), civil.Date{}, false},
		{"at the time", newYork9, utc(2026, 12, 8, 14, 0), civil.Date{}, true},
		{"later the same day, after a restart", newYork9, utc(2026, 12, 8, 20, 0), date(2026, 12, 7), true},
		{"already sent today", newYork9, utc(2026, 12, 8, 20, 0), date(2026, 12, 8), false},
		{"last sent after today", newYork9, utc(2026, 12, 8, 20, 0), date(2026, 12, 9), false},

		// 07:59 UTC on Dec 9 is 23:59 on Dec 8 in Los Angeles: still Dec 8 there.
		{"23:59 west of UTC", mustParse(t, "23:59", "America/Los_Angeles"), utc(2026, 12, 9, 7, 59), date(2026, 12, 7), true},
		// 23:00 UTC on Dec 8 is 08:00 on Dec 9 in Tokyo: a new local day.
		{"a new local day east of UTC", mustParse(t, "08:00", "Asia/Tokyo"), utc(2026, 12, 8, 23, 0), date(2026, 12, 8), true},

		// New York springs forward on 2026-03-08 at 07:00 UTC: 01:59 EST is
		// followed by 03:00 EDT, so 02:30 never happens.
		{"DST skips the time: before the jump", mustParse(t, "02:30", "America/New_York"), utc(2026, 3, 8, 6, 59), civil.Date{}, false},
		{"DST skips the time: first check after it", mustParse(t, "02:30", "America/New_York"), utc(2026, 3, 8, 7, 0), civil.Date{}, true},

		{"zero schedule", Schedule{}, utc(2026, 12, 8, 20, 0), civil.Date{}, false},
	}
	for _, tt := range tests {
		if got := tt.s.IsDue(tt.now, tt.lastSent); got != tt.want {
			t.Errorf("%s: IsDue(%v, %v) = %v, want %v", tt.name, tt.now, tt.lastSent, got, tt.want)
		}
	}
}

// TestIsDueFallBack follows one reminder through the hour New York repeats on
// 2026-11-01: 01:59 EDT is followed by 01:00 EST, so 01:30 happens twice.
func TestIsDueFallBack(t *testing.T) {
	s := mustParse(t, "01:30", "America/New_York")

	first := utc(2026, 11, 1, 5, 30) // 01:30 EDT
	if !s.IsDue(first, civil.Date{}) {
		t.Fatal("first 01:30: IsDue = false, want true")
	}
	lastSent := s.LocalDate(first)
	if lastSent != date(2026, 11, 1) {
		t.Fatalf("LocalDate = %v, want 2026-11-01", lastSent)
	}

	second := utc(2026, 11, 1, 6, 30) // 01:30 EST, an hour later
	if s.IsDue(second, lastSent) {
		t.Error("repeated 01:30: IsDue = true, want false")
	}
}

func TestLocalDate(t *testing.T) {
	s := mustParse(t, "23:59", "America/Los_Angeles")
	// 07:59 UTC on Dec 9 is still Dec 8 in Los Angeles.
	if got := s.LocalDate(utc(2026, 12, 9, 7, 59)); got != date(2026, 12, 8) {
		t.Errorf("LocalDate = %v, want 2026-12-08", got)
	}
	var zero Schedule
	if !zero.LocalDate(utc(2026, 12, 9, 7, 59)).IsZero() || zero.Timezone() != "" || zero.Time() != "" {
		t.Error("zero Schedule: want a zero LocalDate, no time and no time zone")
	}
}

func TestEqual(t *testing.T) {
	// Loaded twice: two different *time.Location pointers.
	a := mustParse(t, "09:00", "America/New_York")
	b := mustParse(t, "09:00", "America/New_York")
	tests := []struct {
		name string
		s, o Schedule
		want bool
	}{
		{"same time and zone, loaded twice", a, b, true},
		{"different minute", a, mustParse(t, "09:01", "America/New_York"), false},
		{"different zone", a, mustParse(t, "09:00", "America/Chicago"), false},
		{"zero and zero", Schedule{}, Schedule{}, true},
		{"zero and midnight UTC", Schedule{}, mustParse(t, "00:00", "UTC"), false},
	}
	for _, tt := range tests {
		if got := tt.s.Equal(tt.o); got != tt.want {
			t.Errorf("%s: Equal = %v, want %v", tt.name, got, tt.want)
		}
	}
}
