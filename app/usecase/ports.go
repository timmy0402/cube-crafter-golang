package usecase

import (
	"context"
	"errors"
	"time"

	"cubecrafter/app/domain/challenge"
	"cubecrafter/app/domain/civil"
	"cubecrafter/app/domain/level"
	"cubecrafter/app/domain/puzzle"
	"cubecrafter/app/domain/reminder"
	"cubecrafter/app/domain/solve"
	"cubecrafter/app/domain/user"
)

// UserRepo finds and creates users.
//
// A use case that writes calls EnsureUser first inside its transaction. Its
// upsert locks the user's row until the transaction ends, so two writes by one
// user run one after the other, and a recompute from the full history can't
// miss a solve that a parallel transaction is about to commit.
type UserRepo interface {
	GetUser(ctx context.Context, discordID int64) (u user.User, ok bool, err error)
	EnsureUser(ctx context.Context, discordID int64, username string) (user.User, error)
}

// SolveRepo stores recorded solves. Every list of attempts is newest first.
type SolveRepo interface {
	InsertSolveTime(ctx context.Context, userID int64, p puzzle.Puzzle, a solve.Attempt) (timeID int64, err error)
	RecentSolveTimes(ctx context.Context, userID int64, p puzzle.Puzzle, limit int) ([]solve.Attempt, error)
	AllSolveTimes(ctx context.Context, userID int64, p puzzle.Puzzle) ([]solve.Attempt, error)
	GetSolveTime(ctx context.Context, timeID int64) (a solve.Attempt, userID int64, p puzzle.Puzzle, ok bool, err error)
	UpdateSolveTime(ctx context.Context, timeID int64, a solve.Attempt) error
	DeleteSolveTime(ctx context.Context, timeID int64) error
}

// StatsRepo stores personal bests, which are always computed from the full
// history (solve.BestsFrom) before they are written.
type StatsRepo interface {
	GetUserStat(ctx context.Context, userID int64, p puzzle.Puzzle) (solve.PersonalBests, error)
	UpsertUserStat(ctx context.Context, userID int64, p puzzle.Puzzle, b solve.PersonalBests) error
}

// ChallengeRepo stores the daily challenge and its entries.
type ChallengeRepo interface {
	GetDailyScramble(ctx context.Context, d civil.Date) (c challenge.Daily, ok bool, err error)
	InsertDailyScramble(ctx context.Context, c challenge.Daily) (inserted bool, err error)
	GetDailySolve(ctx context.Context, userID int64, d civil.Date) (e challenge.Entry, ok bool, err error)
	// InsertDailySolve returns challenge.ErrAlreadyEntered if the user already
	// has an entry for d. The transaction stays usable.
	InsertDailySolve(ctx context.Context, userID int64, d civil.Date, a solve.Attempt) error
	// Leaderboard returns the entries for d of the users with these Discord
	// IDs, in no order: sort them with challenge.Rank.
	Leaderboard(ctx context.Context, d civil.Date, discordIDs []int64) ([]challenge.Standing, error)
}

// ReminderRepo stores daily reminders.
type ReminderRepo interface {
	UpsertDailyReminder(ctx context.Context, userID int64, s reminder.Schedule) error
	GetDailyReminder(ctx context.Context, userID int64) (r reminder.Reminder, ok bool, err error)
	DisableDailyReminder(ctx context.Context, userID int64) (found bool, err error)
	// ActiveDailyReminders also returns the IDs of active reminders whose stored
	// schedule no longer parses, for the caller to log.
	ActiveDailyReminders(ctx context.Context) (active []reminder.Active, badIDs []int64, err error)
	MarkReminderSent(ctx context.Context, reminderID int64, localDay civil.Date) error
}

// LevelRoleRepo stores the roles a server gives for the 3x3 levels. A server
// with none has level roles off.
type LevelRoleRepo interface {
	GetLevelRoles(ctx context.Context, guildID int64) (map[level.Level]int64, error)
	// UpsertLevelRole replaces the role the server had for l, if any.
	UpsertLevelRole(ctx context.Context, guildID int64, l level.Level, roleID int64) error
	DeleteLevelRole(ctx context.Context, guildID, roleID int64) error

	// GetLevelRoleState returns what the level role check needs to know about
	// a user. It has no servers for a user with no row.
	GetLevelRoleState(ctx context.Context, discordID int64) (LevelRoleState, error)
	// UpsertLevelRoleMember stores the level role a user was given in a
	// server, or, with roleID 0, that they weren't in it at that time.
	UpsertLevelRoleMember(ctx context.Context, userID, guildID, roleID int64, at time.Time) error
	// MarkLevelRoleMemberUnfinished stores that the user's roles in a server
	// are about to change. UpsertLevelRoleMember and DeleteLevelRoleMember end
	// that.
	MarkLevelRoleMemberUnfinished(ctx context.Context, userID, guildID int64, at time.Time) error
	DeleteLevelRoleMember(ctx context.Context, userID, guildID int64) error
	// DeleteLevelRoleMembers forgets every user of a server.
	DeleteLevelRoleMembers(ctx context.Context, guildID int64) error
}

// LevelRoleState is a user's best Ao12 of the puzzle with levels, nil if not
// set yet, and every server with level roles on.
type LevelRoleState struct {
	UserID  int64
	Ao12    *time.Duration
	Servers []LevelRoleServer
}

// LevelRoleServer is a server with level roles on, and what is stored about a
// user there.
type LevelRoleServer struct {
	GuildID int64
	Roles   map[level.Level]int64
	// Given is the level role the user was last given there: 0 for none.
	Given int64
	// Checked is when that was, or when they weren't in the server if Given is
	// 0. It is zero for a user never checked there.
	Checked time.Time
	// Unfinished means that a change of their roles was begun there and its
	// outcome never stored, so they may have other level roles than Given.
	Unfinished bool
}

// Store is every repository. A transaction hands its callback one.
type Store interface {
	UserRepo
	SolveRepo
	StatsRepo
	ChallengeRepo
	ReminderRepo
	LevelRoleRepo
}

// TxManager runs fn in a transaction: every Store method called on tx runs in
// it. It commits if fn returns nil and rolls back otherwise, including when fn
// panics.
type TxManager interface {
	WithTx(ctx context.Context, fn func(tx Store) error) error
}

// TxFunc is a function that is a TxManager, as http.HandlerFunc is a Handler.
// It lets an adapter whose transaction callback takes its own client type
// provide a TxManager without a named type.
type TxFunc func(ctx context.Context, fn func(tx Store) error) error

// WithTx calls f.
func (f TxFunc) WithTx(ctx context.Context, fn func(tx Store) error) error {
	return f(ctx, fn)
}

// ErrScramblerUnavailable is wrapped by every error a ScrambleSource or a
// TrainerSource returns: the Scrambler failed, timed out or answered with
// something unusable.
var ErrScramblerUnavailable = errors.New("usecase: the Scrambler is unavailable")

// Scramble is one scramble with its picture.
type Scramble struct {
	Text  string // the moves; can span several lines (megaminx)
	Image string // base64 PNG, as stored in challenge.Daily.Image
}

// ScrambleSource gives scrambles. Its errors wrap ErrScramblerUnavailable.
type ScrambleSource interface {
	// One returns a scramble of p with its picture.
	One(ctx context.Context, p puzzle.Puzzle) (Scramble, error)
	// Many returns n scrambles of p, without pictures.
	Many(ctx context.Context, p puzzle.Puzzle, n int) ([]string, error)
}

// TrainerCase is a case of an algorithm set, with a 3x3 scramble that leads to
// it.
type TrainerCase struct {
	ID       string // as its set names it, such as "Aa" or "21"
	Scramble Scramble
}

// TrainerSource gives scrambles that lead to a case to practice. Its errors
// wrap ErrScramblerUnavailable.
type TrainerSource interface {
	// Case returns the case of set (such as "pll") with this ID, or a random
	// one if caseID is empty.
	Case(ctx context.Context, set, caseID string) (TrainerCase, error)
}

// SolutionSource solves scrambles.
type SolutionSource interface {
	// Solution returns moves that solve a scramble of p, or "" for one that
	// leaves p solved already. Its error is a *MovesError when the scramble is
	// refused; any other wraps ErrScramblerUnavailable. Only a puzzle with
	// HasSolver has solutions.
	Solution(ctx context.Context, p puzzle.Puzzle, scramble string) (string, error)
}

// MovesError is returned for moves a user gave that the Scrambler refuses, such
// as a typo. The Scrambler works, so it doesn't match ErrScramblerUnavailable.
type MovesError struct {
	// Detail is the Scrambler's reason, a sentence to show the user. It repeats
	// the start of the move it is about.
	Detail string
}

func (e *MovesError) Error() string { return "usecase: moves refused: " + e.Detail }

// SolutionChecker tells whether moves solve a scramble. Its error is a
// *MovesError for a scramble or a solution it refuses, and wraps
// ErrScramblerUnavailable otherwise.
type SolutionChecker interface {
	// Check reports whether solution, done after scramble, leaves p solved,
	// however it is then held.
	Check(ctx context.Context, p puzzle.Puzzle, scramble, solution string) (solved bool, err error)
}

// Guild is a Discord server, as a leaderboard needs it.
type Guild struct {
	Name string
	// MemberIDs are the members' Discord user IDs, bots included. The slice
	// may be shared with other callers, so don't change it.
	MemberIDs []int64
}

// MemberSource gives a server's name and its members. A source may keep them
// for a few minutes, so a member who has just joined can be missing for that
// long.
type MemberSource interface {
	GuildMembers(ctx context.Context, guildID int64) (Guild, error)
}

// ErrRecipientUnreachable is wrapped by a Notifier's error when the user can't
// be messaged at all, such as when they don't accept direct messages. Trying
// again won't help.
var ErrRecipientUnreachable = errors.New("usecase: the user can't be messaged")

// ErrRateLimited is wrapped by a Notifier's error when the message was refused
// for now because too many were sent: nothing was sent, and a later try can
// work.
var ErrRateLimited = errors.New("usecase: rate limited, nothing was sent")

// Notifier tells a user something outside any command.
type Notifier interface {
	// RemindDaily reminds the user with this Discord ID to play today's daily
	// challenge. Its error wraps ErrRecipientUnreachable when they can't be
	// messaged, and ErrRateLimited when nothing was sent because of a rate
	// limit.
	RemindDaily(ctx context.Context, discordID int64) error
}

// GuildRoles is a server's roles, as the bot sees them.
type GuildRoles struct {
	// CanManage is whether the bot may create, delete and give roles.
	CanManage bool
	// Below holds every role by its ID: true for one below the bot's highest
	// role. Discord lets the bot give or delete no other.
	Below map[int64]bool
}

// GuildRoleSource gives a server's roles.
type GuildRoleSource interface {
	GuildRoles(ctx context.Context, guildID int64) (GuildRoles, error)
}

// LevelRoleManager changes a server's roles. Its errors wrap
// ErrMissingPermission, ErrUnknownRole or ErrTooManyRoles when Discord gives
// that as the reason.
type LevelRoleManager interface {
	GuildRoleSource
	// CreateLevelRole creates the role for l, which grants no permissions, and
	// returns its ID.
	CreateLevelRole(ctx context.Context, guildID int64, l level.Level) (roleID int64, err error)
	// DeleteRole deletes a role, which also takes it from its members.
	DeleteRole(ctx context.Context, guildID, roleID int64) error
}

// GuildMember is a member of a server.
type GuildMember struct {
	RoleIDs []int64 // without @everyone
	// Pending means that they haven't accepted the server's rules yet, in a
	// server that asks for it (Membership Screening).
	Pending bool
}

// MemberRoleManager reads one member of a server and changes their roles. Its
// errors wrap ErrUnknownMember for a user who isn't in the server,
// ErrUnknownGuild for a server the bot isn't in, ErrRateLimited, and
// ErrMissingPermission or ErrUnknownRole, when Discord gives that as the
// reason.
type MemberRoleManager interface {
	GuildMember(ctx context.Context, guildID, discordID int64) (GuildMember, error)
	AddMemberRole(ctx context.Context, guildID, discordID, roleID int64) error
	RemoveMemberRole(ctx context.Context, guildID, discordID, roleID int64) error
}

var (
	// ErrMissingPermission means that the bot may not do that in the server:
	// it lacks the permission, or the role isn't below its own.
	ErrMissingPermission = errors.New("usecase: the bot lacks the permission")
	// ErrUnknownRole means that the server has no such role, as after an admin
	// deleted it.
	ErrUnknownRole = errors.New("usecase: unknown role")
	// ErrUnknownMember means that the user isn't in the server.
	ErrUnknownMember = errors.New("usecase: not a member of the server")
	// ErrUnknownGuild means that Discord doesn't show the bot this server, as
	// after the bot was removed from it.
	ErrUnknownGuild = errors.New("usecase: unknown server")
	// ErrTooManyRoles means that the server has as many roles as Discord
	// allows.
	ErrTooManyRoles = errors.New("usecase: the server can't have more roles")
)

// Clock tells the time. The daily challenge's "today" comes from it, so a test
// can choose the day.
type Clock interface {
	Now() time.Time
}

// ClockFunc is a function that is a Clock: ClockFunc(time.Now) is the real
// one.
type ClockFunc func() time.Time

// Now calls f.
func (f ClockFunc) Now() time.Time {
	return f()
}
