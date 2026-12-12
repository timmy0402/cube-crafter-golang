package postgres

import (
	"errors"
	"testing"
	"time"
	_ "time/tzdata" // zone rules from the binary, not the machine

	"cubecrafter/app/domain/civil"
	"cubecrafter/app/domain/puzzle"
	"cubecrafter/app/domain/reminder"
	"cubecrafter/app/domain/solve"
)

func TestCentiseconds(t *testing.T) {
	if got := toCS(12340 * time.Millisecond); got != 1234 {
		t.Errorf("toCS(12.34s) = %d, want 1234", got)
	}
	if got := fromCS(1234); got != 12340*time.Millisecond {
		t.Errorf("fromCS(1234) = %v, want 12.34s", got)
	}
	if got := toNullCS(nil); got != nil {
		t.Errorf("toNullCS(nil) = %v, want nil", *got)
	}
	if got := fromNullCS(nil); got != nil {
		t.Errorf("fromNullCS(nil) = %v, want nil", *got)
	}
	if got := fromNullCS(new(toCS(9 * time.Second))); got == nil || *got != 9*time.Second {
		t.Errorf("fromNullCS(toNullCS(9s)) = %v, want 9s", got)
	}
}

func TestDates(t *testing.T) {
	d := civil.Date{Year: 2026, Month: time.December, Day: 8}
	want := time.Date(2026, time.December, 8, 0, 0, 0, 0, time.UTC)
	if got := toPGDate(d); !got.Equal(want) || got.Location() != time.UTC {
		t.Errorf("toPGDate(%s) = %v, want %v", d, got, want)
	}
	if got := fromPGDate(want); got != d {
		t.Errorf("fromPGDate(%v) = %s, want %s", want, got, d)
	}
	// The same instant shown in New York is still 2026-12-07 there; the date
	// column's date is the UTC one.
	ny, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatal(err)
	}
	if got := fromPGDate(want.In(ny)); got != d {
		t.Errorf("fromPGDate(midnight UTC in New York) = %s, want %s", got, d)
	}
}

func TestNullDates(t *testing.T) {
	if got := toPGNullDate(civil.Date{}); got != nil {
		t.Errorf("toPGNullDate(zero) = %v, want nil (NULL)", *got)
	}
	if got := fromPGNullDate(nil); !got.IsZero() {
		t.Errorf("fromPGNullDate(nil) = %s, want the zero Date", got)
	}
	d := civil.Date{Year: 2026, Month: time.March, Day: 8}
	if got := fromPGNullDate(toPGNullDate(d)); got != d {
		t.Errorf("round trip of %s = %s", d, got)
	}
}

func TestSolveTimeToDomain(t *testing.T) {
	at := time.Date(2026, time.December, 8, 10, 0, 0, 0, time.UTC)
	row := SolveTime{TimeID: 7, UserID: 3, PuzzleType: "3x3", RawCS: 1234, Penalty: "+2", SolveAt: at}
	a, p, err := row.toDomain()
	if err != nil {
		t.Fatal(err)
	}
	want := solve.Attempt{ID: 7, Raw: centis(1234), Penalty: solve.PenaltyPlus2, At: at}
	if !sameAttempt(a, want) || p != puzzle.Cube3 {
		t.Errorf("toDomain = %+v, %v; want %+v, 3x3", a, p, want)
	}

	bad := row
	bad.Penalty = "dnf"
	if _, _, err := bad.toDomain(); !errors.Is(err, solve.ErrUnknownPenalty) {
		t.Errorf("penalty %q: err = %v, want ErrUnknownPenalty", bad.Penalty, err)
	}
	bad = row
	bad.PuzzleType = "THREE"
	if _, _, err := bad.toDomain(); !errors.Is(err, puzzle.ErrUnknown) {
		t.Errorf("puzzle %q: err = %v, want puzzle.ErrUnknown", bad.PuzzleType, err)
	}
}

func TestDailySolveToDomain(t *testing.T) {
	row := DailySolve{SolveID: 9, UserID: 3, RawCS: 999, Penalty: "DNF",
		SolveDate: time.Date(2026, time.December, 8, 0, 0, 0, 0, time.UTC)}
	e, err := row.toDomain()
	if err != nil {
		t.Fatal(err)
	}
	if e.Attempt.ID != 0 {
		t.Errorf("Attempt.ID = %d, want 0: solve_id is not a time_id", e.Attempt.ID)
	}
	if e.UserID != 3 || e.Date != (civil.Date{Year: 2026, Month: time.December, Day: 8}) ||
		e.Attempt.Raw != centis(999) || e.Attempt.Penalty != solve.PenaltyDNF {
		t.Errorf("toDomain = %+v", e)
	}
}

func TestDailyReminderToDomain(t *testing.T) {
	row := DailyReminder{ReminderID: 4, UserID: 3, ReminderTime: "09:00", Timezone: "America/New_York", IsActive: true}
	r, err := row.toDomain()
	if err != nil {
		t.Fatal(err)
	}
	want, err := reminder.ParseSchedule("09:00", "America/New_York")
	if err != nil {
		t.Fatal(err)
	}
	if r.ID != 4 || r.UserID != 3 || !r.Active || !r.Schedule.Equal(want) || !r.LastSent.IsZero() {
		t.Errorf("toDomain = %+v, want reminder 4 at 09:00 New York, active, never sent", r)
	}

	row.Timezone = "Mars/Olympus_Mons"
	if _, err := row.toDomain(); !errors.Is(err, reminder.ErrInvalidTimezone) {
		t.Errorf("bad zone: err = %v, want ErrInvalidTimezone", err)
	}
}
