package postgres

import (
	"fmt"
	"time"

	"cubecrafter/app/domain/challenge"
	"cubecrafter/app/domain/civil"
	"cubecrafter/app/domain/puzzle"
	"cubecrafter/app/domain/reminder"
	"cubecrafter/app/domain/solve"
	"cubecrafter/app/domain/user"
)

// One struct per table, matching migrations/. The db tags are the column names
// pgx.RowToStructByName scans by. Times are integer centiseconds, ids and
// Discord snowflakes are int64, and nullable columns are pointers. The Client
// methods scan into these rows and return domain types, through each row's
// toDomain method.

// User is a row of users.
type User struct {
	UserID    int64     `db:"user_id"`
	DiscordID int64     `db:"discord_id"`
	Username  string    `db:"username"`
	JoinDate  time.Time `db:"join_date"`
}

// toDomain returns the user. The join date isn't carried: no feature reads it.
func (r User) toDomain() user.User {
	return user.User{ID: r.UserID, DiscordID: r.DiscordID, Name: r.Username}
}

// SolveTime is a row of solve_times: one recorded solve.
type SolveTime struct {
	TimeID     int64     `db:"time_id"`
	UserID     int64     `db:"user_id"`
	PuzzleType string    `db:"puzzle_type"`
	RawCS      int       `db:"raw_cs"`
	Penalty    string    `db:"penalty"` // a +2 is never folded into raw_cs
	SolveAt    time.Time `db:"solve_at"`
}

// toDomain returns the solve as an attempt with its ID and time set, and the
// puzzle it was solved on.
func (r SolveTime) toDomain() (solve.Attempt, puzzle.Puzzle, error) {
	a, err := attemptFrom(r.RawCS, r.Penalty)
	if err != nil {
		return solve.Attempt{}, 0, fmt.Errorf("solve_times %d: %w", r.TimeID, err)
	}
	p, err := puzzle.Parse(r.PuzzleType)
	if err != nil {
		return solve.Attempt{}, 0, fmt.Errorf("solve_times %d: %w", r.TimeID, err)
	}
	a.ID, a.At = r.TimeID, r.SolveAt
	return a, p, nil
}

// UserStat is a row of user_stats: a user's personal bests for one puzzle.
// A nil best has not been set yet.
type UserStat struct {
	StatID       int64  `db:"stat_id"`
	UserID       int64  `db:"user_id"`
	PuzzleType   string `db:"puzzle_type"`
	BestSingleCS *int   `db:"best_single_cs"`
	BestAo5CS    *int   `db:"best_ao5_cs"`
	BestAo12CS   *int   `db:"best_ao12_cs"`
}

func (r UserStat) toDomain() solve.PersonalBests {
	return solve.PersonalBests{
		Single: fromNullCS(r.BestSingleCS),
		Ao5:    fromNullCS(r.BestAo5CS),
		Ao12:   fromNullCS(r.BestAo12CS),
	}
}

// DailyScramble is a row of daily_scrambles: the scramble for one UTC day.
type DailyScramble struct {
	ScrambleID   int64     `db:"scramble_id"`
	ScrambleDate time.Time `db:"scramble_date"`
	PuzzleType   string    `db:"puzzle_type"`
	ScrambleText string    `db:"scramble_text"`
	Image        string    `db:"image"` // base64 PNG from the Scrambler
}

func (r DailyScramble) toDomain() (challenge.Daily, error) {
	p, err := puzzle.Parse(r.PuzzleType)
	if err != nil {
		return challenge.Daily{}, fmt.Errorf("daily_scrambles %d: %w", r.ScrambleID, err)
	}
	return challenge.Daily{
		Date:     fromPGDate(r.ScrambleDate),
		Puzzle:   p,
		Scramble: r.ScrambleText,
		Image:    r.Image,
	}, nil
}

// DailySolve is a row of daily_solves: a user's entry for one UTC day.
type DailySolve struct {
	SolveID   int64     `db:"solve_id"`
	UserID    int64     `db:"user_id"`
	RawCS     int       `db:"raw_cs"`
	Penalty   string    `db:"penalty"` // a +2 is never folded into raw_cs
	SolveDate time.Time `db:"solve_date"`
}

// toDomain returns the entry. Its Attempt.ID stays 0: solve_id belongs to this
// table, not to solve_times, so it must not pass for a time_id.
func (r DailySolve) toDomain() (challenge.Entry, error) {
	a, err := attemptFrom(r.RawCS, r.Penalty)
	if err != nil {
		return challenge.Entry{}, fmt.Errorf("daily_solves %d: %w", r.SolveID, err)
	}
	return challenge.Entry{UserID: r.UserID, Date: fromPGDate(r.SolveDate), Attempt: a}, nil
}

// DailyReminder is a row of daily_reminders. Each user has at most one.
type DailyReminder struct {
	ReminderID   int64      `db:"reminder_id"`
	UserID       int64      `db:"user_id"`
	ReminderTime string     `db:"reminder_time"` // HH:MM, 24-hour
	Timezone     string     `db:"timezone"`      // IANA name
	IsActive     bool       `db:"is_active"`
	LastSentDate *time.Time `db:"last_sent_date"` // the user's local date; NULL if never sent
	CreatedAt    time.Time  `db:"created_at"`
	UpdatedAt    time.Time  `db:"updated_at"`
}

// toDomain returns the reminder. It fails if the stored time or zone no longer
// parses, such as a zone removed from the time zone database.
func (r DailyReminder) toDomain() (reminder.Reminder, error) {
	s, err := reminder.ParseSchedule(r.ReminderTime, r.Timezone)
	if err != nil {
		return reminder.Reminder{}, fmt.Errorf("daily_reminders %d: %w", r.ReminderID, err)
	}
	return reminder.Reminder{
		ID:       r.ReminderID,
		UserID:   r.UserID,
		Schedule: s,
		Active:   r.IsActive,
		LastSent: fromPGNullDate(r.LastSentDate),
	}, nil
}

// LevelRole is a row of level_roles: the role a server gives for one 3x3
// level.
type LevelRole struct {
	GuildID int64 `db:"guild_id"`
	Level   int   `db:"level"` // in whole seconds: 20 is sub-20
	RoleID  int64 `db:"role_id"`
}

// CommandLog is a row of command_log: one slash command used.
type CommandLog struct {
	LogID       int64     `db:"log_id"`
	CommandName string    `db:"command_name"`
	UsedAt      time.Time `db:"used_at"`
}

// CommandTrack is a row of command_track: how often a command was used in a
// month.
type CommandTrack struct {
	CommandName string `db:"command_name"`
	UsageMonth  string `db:"usage_month"` // yyyy-MM
	UsageCount  int    `db:"usage_count"`
}

// attemptFrom builds an attempt from a raw_cs and a penalty column. It goes
// through NewAttempt like every attempt; a stored time is already whole
// centiseconds, so nothing is truncated.
func attemptFrom(rawCS int, penalty string) (solve.Attempt, error) {
	p, err := solve.ParsePenalty(penalty)
	if err != nil {
		return solve.Attempt{}, err
	}
	return solve.NewAttempt(fromCS(rawCS), p)
}

// toCS returns d in whole centiseconds, the unit of every time column.
func toCS(d time.Duration) int { return int(d / solve.Centisecond) }

// fromCS returns a time column's centiseconds as a duration.
func fromCS(cs int) time.Duration { return time.Duration(cs) * solve.Centisecond }

// toNullCS converts a best that may be unset. nil stays nil, which writes NULL.
func toNullCS(d *time.Duration) *int {
	if d == nil {
		return nil
	}
	return new(toCS(*d))
}

// fromNullCS converts a nullable best column. NULL reads as nil: not set yet.
func fromNullCS(cs *int) *time.Duration {
	if cs == nil {
		return nil
	}
	return new(fromCS(*cs))
}

// toPGDate returns d as a value for a date column: midnight UTC on that date.
func toPGDate(d civil.Date) time.Time {
	return time.Date(d.Year, d.Month, d.Day, 0, 0, 0, 0, time.UTC)
}

// fromPGDate returns the date of a scanned date column, which pgx gives as
// midnight UTC.
func fromPGDate(t time.Time) civil.Date { return civil.DateOf(t.UTC()) }

// toPGNullDate returns nil, which writes NULL, for the zero Date. It must not
// go through toPGDate: time.Date(0, 0, 0, …) is a real date, 30 November 2 BC.
func toPGNullDate(d civil.Date) *time.Time {
	if d.IsZero() {
		return nil
	}
	return new(toPGDate(d))
}

// fromPGNullDate reads a nullable date column. NULL reads as the zero Date,
// "never".
func fromPGNullDate(t *time.Time) civil.Date {
	if t == nil {
		return civil.Date{}
	}
	return fromPGDate(*t)
}
