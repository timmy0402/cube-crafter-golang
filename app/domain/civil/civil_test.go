package civil

import (
	"testing"
	"time"
	_ "time/tzdata" // the zone database, so the test doesn't depend on the machine's
)

func TestDateOf(t *testing.T) {
	newYork, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatal(err)
	}
	instant := time.Date(2026, 12, 9, 3, 0, 0, 0, time.UTC) // 22:00 on Dec 8 in New York

	if got, want := DateOf(instant), (Date{2026, time.December, 9}); got != want {
		t.Errorf("DateOf(UTC) = %v, want %v", got, want)
	}
	if got, want := DateOf(instant.In(newYork)), (Date{2026, time.December, 8}); got != want {
		t.Errorf("DateOf(New York) = %v, want %v", got, want)
	}
}

func TestString(t *testing.T) {
	tests := []struct {
		d    Date
		want string
	}{
		{Date{2026, time.December, 8}, "2026-12-08"},
		{Date{2027, time.January, 1}, "2027-01-01"},
		{Date{}, "0000-00-00"},
	}
	for _, tt := range tests {
		if got := tt.d.String(); got != tt.want {
			t.Errorf("%#v.String() = %q, want %q", tt.d, got, tt.want)
		}
	}
}

func TestCompare(t *testing.T) {
	tests := []struct {
		d, e Date
		want int
	}{
		{Date{2026, time.December, 8}, Date{2026, time.December, 8}, 0},
		{Date{2026, time.December, 8}, Date{2026, time.December, 9}, -1},
		{Date{2026, time.December, 31}, Date{2027, time.January, 1}, -1},  // year beats month and day
		{Date{2026, time.November, 30}, Date{2026, time.December, 1}, -1}, // month beats day
		{Date{2026, time.December, 9}, Date{2026, time.December, 8}, 1},
		{Date{}, Date{1, time.January, 1}, -1}, // zero is before every real date
	}
	for _, tt := range tests {
		if got := tt.d.Compare(tt.e); got != tt.want {
			t.Errorf("%v.Compare(%v) = %d, want %d", tt.d, tt.e, got, tt.want)
		}
		if got := tt.d.Before(tt.e); got != (tt.want < 0) {
			t.Errorf("%v.Before(%v) = %v, want %v", tt.d, tt.e, got, tt.want < 0)
		}
	}
}

func TestIsZero(t *testing.T) {
	if !(Date{}).IsZero() {
		t.Error("Date{}.IsZero() = false, want true")
	}
	if (Date{2026, time.December, 8}).IsZero() {
		t.Error("2026-12-08 IsZero() = true, want false")
	}
}
