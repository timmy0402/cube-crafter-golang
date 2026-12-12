// Package reminder holds the daily reminder rules: a schedule is a time of day
// in an IANA time zone, and a reminder fires at most once per local day, at or
// after that time.
package reminder

import (
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"cubecrafter/app/domain/civil"
)

var (
	ErrInvalidTime     = errors.New("reminder: time must be 24-hour HH:MM")
	ErrInvalidTimezone = errors.New("reminder: unknown IANA time zone")
)

// timePattern is the HH:MM form, 00:00 to 23:59. The reminder_time column has
// the same CHECK.
var timePattern = regexp.MustCompile(`^([01][0-9]|2[0-3]):[0-5][0-9]$`)

// Schedule is a validated reminder time: a time of day in a time zone. The
// zero Schedule is never due. Build one with ParseSchedule.
type Schedule struct {
	hour, minute int
	loc          *time.Location
}

// ParseSchedule validates a time and a time zone as typed by a user or read
// from the database. Surrounding spaces are ignored. hhmm must be 24-hour
// HH:MM, such as "09:00"; tz must be an IANA name, such as "America/New_York"
// or "UTC". The two errors differ, so the reply can say which input was wrong.
func ParseSchedule(hhmm, tz string) (Schedule, error) {
	hhmm, tz = strings.TrimSpace(hhmm), strings.TrimSpace(tz)
	if !timePattern.MatchString(hhmm) {
		return Schedule{}, fmt.Errorf("%w: %q", ErrInvalidTime, hhmm)
	}
	// time.LoadLocation treats "" as UTC and "Local" as the server's own zone;
	// neither is a zone a user means.
	if tz == "" || tz == "Local" {
		return Schedule{}, fmt.Errorf("%w: %q", ErrInvalidTimezone, tz)
	}
	loc, err := time.LoadLocation(tz)
	if err != nil {
		return Schedule{}, fmt.Errorf("%w: %q", ErrInvalidTimezone, tz)
	}
	hour, _ := strconv.Atoi(hhmm[:2])
	minute, _ := strconv.Atoi(hhmm[3:])
	return Schedule{hour: hour, minute: minute, loc: loc}, nil
}

// Time returns the time of day as stored: "09:00". It is empty for the zero
// Schedule, so storing one by mistake fails the reminder_time CHECK instead of
// saving a midnight reminder in no time zone.
func (s Schedule) Time() string {
	if s.loc == nil {
		return ""
	}
	return fmt.Sprintf("%02d:%02d", s.hour, s.minute)
}

// Equal reports whether s and o are the same time in the same zone. Use it
// instead of ==: time.LoadLocation returns a new *time.Location on every call
// (only UTC is shared), so == is false for two identical New York schedules.
func (s Schedule) Equal(o Schedule) bool {
	return s.hour == o.hour && s.minute == o.minute && s.Timezone() == o.Timezone()
}

// Timezone returns the IANA name as stored, such as "America/New_York". It is
// empty for the zero Schedule.
func (s Schedule) Timezone() string {
	if s.loc == nil {
		return ""
	}
	return s.loc.String()
}

// LocalDate returns the user's local date at now: the date to store as
// last_sent_date after a reminder fires.
func (s Schedule) LocalDate(now time.Time) civil.Date {
	if s.loc == nil {
		return civil.Date{}
	}
	return civil.DateOf(now.In(s.loc))
}

// IsDue reports whether the reminder should fire at now, given the local date
// it last fired (the zero Date if never). It fires once per local day, at the
// first check at or after the scheduled time:
//   - A check made late, after a restart, still fires that day.
//   - When a DST jump skips the scheduled time, it fires at the first check
//     after the jump.
//   - When a DST fall-back repeats it, the first one fires and the repeat finds
//     lastSent already set to today.
//
// A lastSent after today is treated as sent too, so a reminder never fires
// twice for one local day.
func (s Schedule) IsDue(now time.Time, lastSent civil.Date) bool {
	if s.loc == nil {
		return false
	}
	local := now.In(s.loc)
	if !lastSent.Before(civil.DateOf(local)) {
		return false
	}
	h, m := local.Hour(), local.Minute()
	return h > s.hour || h == s.hour && m >= s.minute
}

// Reminder is a user's daily reminder.
type Reminder struct {
	ID       int64 // daily_reminders.reminder_id
	UserID   int64
	Schedule Schedule
	Active   bool
	LastSent civil.Date // the user's local date it last fired; zero if never
}

// Active is an active reminder with the Discord ID to send it to.
type Active struct {
	Reminder
	DiscordID int64
}
