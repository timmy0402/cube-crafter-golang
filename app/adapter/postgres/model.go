package postgres

import "time"

// One struct per table, matching migrations/. The db tags are the column names
// pgx.RowToStructByName scans by. Times are integer centiseconds, ids and
// Discord snowflakes are int64, and nullable columns are pointers.

// Penalty values stored in solve_times.penalty and daily_solves.penalty. A +2
// is never folded into raw_cs.
const (
	PenaltyCompleted = "Completed"
	PenaltyPlus2     = "+2"
	PenaltyDNF       = "DNF"
)

// User is a row of users.
type User struct {
	UserID    int64     `db:"user_id"`
	DiscordID int64     `db:"discord_id"`
	Username  string    `db:"username"`
	JoinDate  time.Time `db:"join_date"`
}

// SolveTime is a row of solve_times: one recorded solve.
type SolveTime struct {
	TimeID     int64     `db:"time_id"`
	UserID     int64     `db:"user_id"`
	PuzzleType string    `db:"puzzle_type"`
	RawCS      int       `db:"raw_cs"`
	Penalty    string    `db:"penalty"`
	SolveAt    time.Time `db:"solve_at"`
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

// DailyScramble is a row of daily_scrambles: the scramble for one UTC day.
type DailyScramble struct {
	ScrambleID   int64     `db:"scramble_id"`
	ScrambleDate time.Time `db:"scramble_date"`
	PuzzleType   string    `db:"puzzle_type"`
	ScrambleText string    `db:"scramble_text"`
	Image        string    `db:"image"` // base64 PNG from the Scrambler
}

// DailySolve is a row of daily_solves: a user's entry for one UTC day.
type DailySolve struct {
	SolveID   int64     `db:"solve_id"`
	UserID    int64     `db:"user_id"`
	RawCS     int       `db:"raw_cs"`
	Penalty   string    `db:"penalty"`
	SolveDate time.Time `db:"solve_date"`
}

// DailyReminder is a row of daily_reminders. Each user has at most one.
type DailyReminder struct {
	ReminderID   int64      `db:"reminder_id"`
	UserID       int64      `db:"user_id"`
	ReminderTime string     `db:"reminder_time"` // HH:MM, 24-hour
	Timezone     string     `db:"timezone"`      // IANA name
	IsActive     bool       `db:"is_active"`
	LastSentDate *time.Time `db:"last_sent_date"` // in the reminder's timezone
	CreatedAt    time.Time  `db:"created_at"`
	UpdatedAt    time.Time  `db:"updated_at"`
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
