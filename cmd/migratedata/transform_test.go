package main

import (
	"errors"
	"testing"
	"time"

	"cubecrafter/app/domain/solve"
)

func TestCentisFromDecimal(t *testing.T) {
	tests := []struct {
		in      string
		want    int
		wantErr bool
	}{
		{"12.34", 1234, false},
		{"12.3", 1230, false},
		{"12", 1200, false},
		{"0.05", 5, false},
		{" 7.10 ", 710, false},
		{"12345678.99", 1234567899, false},
		{"1.234", 0, true},
		{"-1.00", 0, true},
		{"+1.00", 0, true},
		{"1.-5", 0, true},
		{"abc", 0, true},
		{"", 0, true},
	}
	for _, tt := range tests {
		got, err := centisFromDecimal(tt.in)
		if (err != nil) != tt.wantErr || got != tt.want {
			t.Errorf("centisFromDecimal(%q) = %d, %v; want %d, error %v", tt.in, got, err, tt.want, tt.wantErr)
		}
	}
}

func TestCentisFromFloat(t *testing.T) {
	tests := []struct {
		in   float64
		want int
	}{
		{12.34, 1234},
		{0.1 + 0.2, 30}, // 0.30000000000000004
		{15.675, 1568},  // 1567.4999… in binary, but * 100 rounds to 1567.5
		{9.999, 1000},
		{0, 0},
	}
	for _, tt := range tests {
		if got := centisFromFloat(tt.in); got != tt.want {
			t.Errorf("centisFromFloat(%v) = %d, want %d", tt.in, got, tt.want)
		}
	}
}

func TestRawCS(t *testing.T) {
	tests := []struct {
		stored  int
		p       solve.Penalty
		want    int
		wantErr bool
	}{
		{1434, solve.PenaltyPlus2, 1234, false},
		{1434, solve.PenaltyNone, 1434, false},
		{1434, solve.PenaltyDNF, 1434, false}, // a +2 later marked DNF keeps its 2 s (14.10)
		{200, solve.PenaltyPlus2, 0, false},
		{150, solve.PenaltyPlus2, 0, true},
	}
	for _, tt := range tests {
		got, err := rawCS(tt.stored, tt.p)
		if (err != nil) != tt.wantErr || got != tt.want {
			t.Errorf("rawCS(%d, %v) = %d, %v; want %d, error %v", tt.stored, tt.p, got, err, tt.want, tt.wantErr)
		}
	}
}

func TestPenaltyFrom(t *testing.T) {
	if p, err := penaltyFrom(nil); err != nil || p != solve.PenaltyNone {
		t.Errorf("penaltyFrom(NULL) = %v, %v; want Completed", p, err)
	}
	if p, err := penaltyFrom(new("+2")); err != nil || p != solve.PenaltyPlus2 {
		t.Errorf("penaltyFrom(+2) = %v, %v; want +2", p, err)
	}
	if _, err := penaltyFrom(new("dnf")); !errors.Is(err, solve.ErrUnknownPenalty) {
		t.Errorf("penaltyFrom(dnf) error = %v, want ErrUnknownPenalty", err)
	}
}

func TestMonthFrom(t *testing.T) {
	if got, err := monthFrom("03-2026"); err != nil || got != "2026-03" {
		t.Errorf("monthFrom(03-2026) = %q, %v; want 2026-03", got, err)
	}
	for _, bad := range []string{"2026-03", "13-2026", "3-2026", ""} {
		if _, err := monthFrom(bad); err == nil {
			t.Errorf("monthFrom(%q) succeeded, want an error", bad)
		}
	}
}

func TestAsUTC(t *testing.T) {
	ny, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatal(err)
	}
	// The wall clock is kept and read as UTC, whatever zone the driver set.
	got := asUTC(time.Date(2026, time.December, 8, 23, 30, 0, 0, ny))
	if want := time.Date(2026, time.December, 8, 23, 30, 0, 0, time.UTC); !got.Equal(want) {
		t.Errorf("asUTC = %v, want %v", got, want)
	}
}

// TestRowsMatchColumns checks that every table gives as many values per row
// as it names columns, and that a copyable source yields no problem.
func TestRowsMatchColumns(t *testing.T) {
	src := sampleSource()
	for _, tbl := range tables() {
		rows := 0
		for row, err := range tbl.rows(t.Context(), src) {
			if err != nil {
				t.Fatalf("%s: %v", tbl.source, err)
			}
			if len(row) != len(tbl.columns) {
				t.Errorf("%s gives %d values for %d columns", tbl.source, len(row), len(tbl.columns))
			}
			rows++
		}
		if rows == 0 {
			t.Errorf("%s gave no rows", tbl.source)
		}
	}
}

func TestLatestMigration(t *testing.T) {
	got, err := latestMigration()
	if err != nil || got != 10 {
		t.Fatalf("latestMigration() = %d, %v; want 10", got, err)
	}
}
