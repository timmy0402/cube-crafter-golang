// Package civil holds Date, a calendar date with no time of day and no time
// zone: the value a PostgreSQL date column stores. The daily challenge is keyed
// by a UTC date, and a reminder remembers the user's local date it last fired.
package civil

import (
	"cmp"
	"fmt"
	"time"
)

// Date is a calendar date. The zero value is not a real date and comes before
// every real one, so it can mean "never".
type Date struct {
	Year  int
	Month time.Month
	Day   int
}

// DateOf returns the date t falls on in t's own location. Convert t first to
// choose the zone: DateOf(t.UTC()) is the UTC date.
func DateOf(t time.Time) Date {
	y, m, d := t.Date()
	return Date{Year: y, Month: m, Day: d}
}

// String returns the date as YYYY-MM-DD.
func (d Date) String() string {
	return fmt.Sprintf("%04d-%02d-%02d", d.Year, int(d.Month), d.Day)
}

// IsZero reports whether d is the zero Date.
func (d Date) IsZero() bool { return d == Date{} }

// Compare returns -1 if d is before e, 0 if they are the same date and +1 if d
// is after e.
func (d Date) Compare(e Date) int {
	return cmp.Or(
		cmp.Compare(d.Year, e.Year),
		cmp.Compare(d.Month, e.Month),
		cmp.Compare(d.Day, e.Day),
	)
}

// Before reports whether d is before e.
func (d Date) Before(e Date) bool { return d.Compare(e) < 0 }
