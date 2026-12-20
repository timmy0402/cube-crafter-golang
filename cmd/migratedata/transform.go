package main

import (
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"cubecrafter/app/domain/puzzle"
	"cubecrafter/app/domain/reminder"
	"cubecrafter/app/domain/solve"
)

// Rows as read from Azure SQL, one type per source table, with the Go types
// the driver gives. Nullable columns are pointers. DECIMAL columns are read as
// text, so no float sits between the stored value and its centiseconds.
type (
	srcUser struct {
		UserID    int64
		DiscordID int64
		Username  string
		JoinDate  time.Time
	}
	srcSolveTime struct {
		TimeID      int64
		UserID      *int64
		SolveTime   string // DECIMAL(10,2), +2 folded in
		PuzzleType  string
		SolveAt     time.Time
		SolveStatus *string
	}
	srcUserStat struct {
		StatID                        int64
		UserID                        int64
		PuzzleType                    string
		BestSingle, BestAo5, BestAo12 *string // DECIMAL(10,2)
	}
	srcDailyScramble struct {
		ScrambleID   int64
		ScrambleText string
		ScrambleDate time.Time
		PuzzleType   string
		ImageString  string
	}
	srcDailySolve struct {
		SolveID     int64
		UserID      *int64
		SolveTime   float64 // FLOAT, +2 folded in
		SolveDate   time.Time
		SolveStatus string
	}
	srcDailyReminder struct {
		ReminderID   int64
		UserID       int64
		ReminderTime string
		Timezone     string
		IsActive     bool
		LastSentDate *time.Time
		CreatedAt    time.Time
		UpdatedAt    time.Time
	}
	srcCommandLog struct {
		LogID       int64
		CommandName *string
		UseTime     *time.Time // DATE
	}
	srcCommandTrack struct {
		CommandName string
		UsageMonth  string // MM-yyyy
		UsageCount  int64
	}
)

// problem is a source row that can't be copied as it is: the transform
// refuses it, or the target would. check lists every one; copy stops at the
// first.
type problem struct {
	table string // the Azure SQL table
	key   string // the row's key, such as "TimeID 12"
	err   error
}

func (p *problem) Error() string { return fmt.Sprintf("%s %s: %v", p.table, p.key, p.err) }
func (p *problem) Unwrap() error { return p.err }

// duplicate is a second daily scramble for one date, or a second daily entry
// by one user on one day, which a unique key in PostgreSQL would refuse.
// Unlike a problem it doesn't stop copy: copy skips it and keeps the earlier
// row, the one with the lowest id (Build Plan 14.9). check lists duplicates
// apart from the problems.
type duplicate struct{ problem }

// plus2CS is the +2 that the old timer folded into stored times.
const plus2CS = 200

var errNegative = errors.New("negative once the +2 is taken off")

// centisFromDecimal parses a DECIMAL(10,2) as SQL Server prints it, such as
// "12.34", "12.3" or "12", into whole centiseconds, exactly.
func centisFromDecimal(s string) (int, error) {
	whole, frac, _ := strings.Cut(strings.TrimSpace(s), ".")
	if len(frac) > 2 {
		return 0, fmt.Errorf("decimal %q has more than 2 places", s)
	}
	w, err := strconv.Atoi(whole)
	if err != nil || w < 0 || strings.HasPrefix(whole, "+") {
		return 0, fmt.Errorf("decimal %q is not a time", s)
	}
	f := 0
	if frac != "" {
		f, err = strconv.Atoi(frac + strings.Repeat("0", 2-len(frac)))
		if err != nil || f < 0 || strings.HasPrefix(frac, "+") {
			return 0, fmt.Errorf("decimal %q is not a time", s)
		}
	}
	return w*100 + f, nil
}

// centisFromFloat rounds a FLOAT number of seconds to the nearest centisecond,
// half away from zero, as T-SQL's ROUND does.
func centisFromFloat(f float64) int { return int(math.Round(f * 100)) }

// penaltyFrom reads SolveStatus. NULL, which the old column allowed, means
// Completed: penalty is NOT NULL.
func penaltyFrom(status *string) (solve.Penalty, error) {
	if status == nil {
		return solve.PenaltyNone, nil
	}
	return solve.ParsePenalty(*status)
}

// rawCS takes the folded +2 back out of a stored time.
func rawCS(storedCS int, p solve.Penalty) (int, error) {
	if p == solve.PenaltyPlus2 {
		storedCS -= plus2CS
	}
	if storedCS < 0 {
		return 0, errNegative
	}
	return storedCS, nil
}

// monthFrom turns CommandTrack's MM-yyyy into yyyy-MM.
func monthFrom(s string) (string, error) {
	t, err := time.Parse("01-2006", s)
	if err != nil {
		return "", fmt.Errorf("month %q is not MM-yyyy", s)
	}
	return t.Format("2006-01"), nil
}

// asUTC reads a DATETIME or DATE, which has no zone, as UTC: Azure SQL
// Database runs in UTC (check prints CURRENT_TIMEZONE() to confirm).
func asUTC(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), t.Day(), t.Hour(), t.Minute(), t.Second(), t.Nanosecond(), time.UTC)
}

// One function per table turns a source row into the target row's values, in
// the order of that table's columns (tables.go). An error is a *problem.

func userRow(r srcUser) ([]any, error) {
	return []any{r.UserID, r.DiscordID, r.Username, asUTC(r.JoinDate)}, nil
}

func solveTimeRow(r srcSolveTime) ([]any, error) {
	fail := func(err error) ([]any, error) {
		return nil, &problem{"SolveTimes", fmt.Sprintf("TimeID %d", r.TimeID), err}
	}
	if r.UserID == nil {
		return fail(errors.New("UserID is NULL"))
	}
	p, err := puzzle.Parse(r.PuzzleType)
	if err != nil {
		return fail(err)
	}
	pen, err := penaltyFrom(r.SolveStatus)
	if err != nil {
		return fail(err)
	}
	stored, err := centisFromDecimal(r.SolveTime)
	if err != nil {
		return fail(err)
	}
	raw, err := rawCS(stored, pen)
	if err != nil {
		return fail(fmt.Errorf("SolveTime %s: %w", r.SolveTime, err))
	}
	return []any{r.TimeID, *r.UserID, p.Key(), raw, pen.String(), asUTC(r.SolveAt)}, nil
}

func userStatRow(r srcUserStat) ([]any, error) {
	fail := func(err error) ([]any, error) {
		return nil, &problem{"UserStats", fmt.Sprintf("StatID %d", r.StatID), err}
	}
	p, err := puzzle.Parse(r.PuzzleType)
	if err != nil {
		return fail(err)
	}
	row := []any{r.StatID, r.UserID, p.Key()}
	for _, best := range []*string{r.BestSingle, r.BestAo5, r.BestAo12} {
		if best == nil {
			row = append(row, nil)
			continue
		}
		cs, err := centisFromDecimal(*best)
		if err != nil {
			return fail(err)
		}
		row = append(row, cs)
	}
	return row, nil
}

func dailyScrambleRow(r srcDailyScramble) ([]any, error) {
	p, err := puzzle.Parse(r.PuzzleType)
	if err != nil {
		return nil, &problem{"DailyScramble", fmt.Sprintf("ScrambleID %d", r.ScrambleID), err}
	}
	return []any{r.ScrambleID, asUTC(r.ScrambleDate), p.Key(), r.ScrambleText, r.ImageString}, nil
}

func dailySolveRow(r srcDailySolve) ([]any, error) {
	fail := func(err error) ([]any, error) {
		return nil, &problem{"DailySolves", fmt.Sprintf("SolveID %d", r.SolveID), err}
	}
	if r.UserID == nil {
		return fail(errors.New("UserID is NULL"))
	}
	pen, err := solve.ParsePenalty(r.SolveStatus)
	if err != nil {
		return fail(err)
	}
	raw, err := rawCS(centisFromFloat(r.SolveTime), pen)
	if err != nil {
		return fail(fmt.Errorf("SolveTime %v: %w", r.SolveTime, err))
	}
	return []any{r.SolveID, *r.UserID, raw, pen.String(), asUTC(r.SolveDate)}, nil
}

func dailyReminderRow(r srcDailyReminder) ([]any, error) {
	// The bot reads every reminder through ParseSchedule, so one it can't
	// parse would never fire.
	if _, err := reminder.ParseSchedule(r.ReminderTime, r.Timezone); err != nil {
		return nil, &problem{"DailyReminders", fmt.Sprintf("ReminderID %d", r.ReminderID), err}
	}
	var lastSent *time.Time
	if r.LastSentDate != nil {
		lastSent = new(asUTC(*r.LastSentDate))
	}
	return []any{r.ReminderID, r.UserID, strings.TrimSpace(r.ReminderTime), strings.TrimSpace(r.Timezone),
		r.IsActive, lastSent, asUTC(r.CreatedAt), asUTC(r.UpdatedAt)}, nil
}

func commandLogRow(r srcCommandLog) ([]any, error) {
	fail := func(err error) ([]any, error) {
		return nil, &problem{"CommandLog", fmt.Sprintf("LogID %d", r.LogID), err}
	}
	// Both columns allow NULL in the source; both targets are NOT NULL.
	if r.CommandName == nil {
		return fail(errors.New("CommandName is NULL"))
	}
	if r.UseTime == nil {
		return fail(errors.New("UseTime is NULL"))
	}
	// The old column is a DATE, so every use is recorded at midnight UTC.
	return []any{r.LogID, *r.CommandName, asUTC(*r.UseTime)}, nil
}

func commandTrackRow(r srcCommandTrack) ([]any, error) {
	month, err := monthFrom(r.UsageMonth)
	if err != nil {
		return nil, &problem{"CommandTrack", fmt.Sprintf("%s %s", r.CommandName, r.UsageMonth), err}
	}
	return []any{r.CommandName, month, r.UsageCount}, nil
}
