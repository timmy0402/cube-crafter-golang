package usecase

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"math"
	"slices"
	"testing"
	"time"

	"cubecrafter/app/domain/challenge"
	"cubecrafter/app/domain/civil"
	"cubecrafter/app/domain/puzzle"
	"cubecrafter/app/domain/reminder"
	"cubecrafter/app/domain/solve"
	"cubecrafter/app/domain/user"
)

// secs turns seconds into a Duration of whole centiseconds, so a test can write
// 10.50 without float error reaching the result.
func secs(s float64) time.Duration {
	return time.Duration(math.Round(s*100)) * solve.Centisecond
}

// start is the time solves are dated from: a solve with ID n was done n
// minutes after it, so a later solve is always newer.
var start = time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)

type storedSolve struct {
	userID  int64
	puzzle  puzzle.Puzzle
	attempt solve.Attempt
}

type statKey struct {
	userID int64
	puzzle puzzle.Puzzle
}

type dailyKey struct {
	userID int64
	date   civil.Date
}

// fakeStore is an in-memory Store. It implements only the methods the solve,
// daily and reminder use cases call: the embedded Store is nil, so any other
// method panics.
type fakeStore struct {
	Store

	users     map[int64]user.User // by Discord ID
	solves    map[int64]storedSolve
	stats     map[statKey]solve.PersonalBests
	daily     map[dailyKey]solve.Attempt // daily challenge entries
	dailies   map[civil.Date]challenge.Daily
	reminders map[int64]reminder.Reminder // by user ID
	nextID    int64                       // the next user_id, time_id or reminder_id handed out
	calls     []string                    // every method called, in order; kept on a rollback

	// reminderErr, when set, is what every reminder method returns, as a
	// database that is down would.
	reminderErr error
	// markErr, when set, is what MarkReminderSent returns.
	markErr error
	// onMark, when set, runs at the start of MarkReminderSent: a test cancels
	// the check's context there, as a shutdown arriving during the mark.
	onMark func()
	// badReminders are the IDs ActiveDailyReminders reports as unparsable.
	badReminders []int64
}

func newFakeStore() *fakeStore {
	return &fakeStore{
		users:     make(map[int64]user.User),
		solves:    make(map[int64]storedSolve),
		stats:     make(map[statKey]solve.PersonalBests),
		daily:     make(map[dailyKey]solve.Attempt),
		dailies:   make(map[civil.Date]challenge.Daily),
		reminders: make(map[int64]reminder.Reminder),
		nextID:    1,
	}
}

// addUser stores a user and returns it.
func (s *fakeStore) addUser(discordID int64, name string) user.User {
	u := user.User{ID: s.nextID, DiscordID: discordID, Name: name}
	s.nextID++
	s.users[discordID] = u
	return u
}

// addSolve stores a solve of p by userID, newer than every solve added before
// it, and returns its time ID.
func (s *fakeStore) addSolve(userID int64, p puzzle.Puzzle, raw float64, pen solve.Penalty) int64 {
	id := s.nextID
	s.nextID++
	a := solve.Attempt{ID: id, Raw: secs(raw), Penalty: pen, At: start.Add(time.Duration(id) * time.Minute)}
	s.solves[id] = storedSolve{userID: userID, puzzle: p, attempt: a}
	return id
}

func (s *fakeStore) GetUser(_ context.Context, discordID int64) (user.User, bool, error) {
	s.calls = append(s.calls, "GetUser")
	u, ok := s.users[discordID]
	return u, ok, nil
}

func (s *fakeStore) EnsureUser(_ context.Context, discordID int64, username string) (user.User, error) {
	s.calls = append(s.calls, "EnsureUser")
	u, ok := s.users[discordID]
	if !ok {
		return s.addUser(discordID, username), nil
	}
	u.Name = username
	s.users[discordID] = u
	return u, nil
}

// history returns the user's solves of p, newest first, as the adapter orders
// them: solve_at DESC, time_id DESC.
func (s *fakeStore) history(userID int64, p puzzle.Puzzle) []solve.Attempt {
	var out []solve.Attempt
	for _, r := range s.solves {
		if r.userID == userID && r.puzzle == p {
			out = append(out, r.attempt)
		}
	}
	slices.SortFunc(out, func(a, b solve.Attempt) int {
		return cmp.Or(b.At.Compare(a.At), cmp.Compare(b.ID, a.ID))
	})
	return out
}

func (s *fakeStore) RecentSolveTimes(_ context.Context, userID int64, p puzzle.Puzzle, limit int) ([]solve.Attempt, error) {
	s.calls = append(s.calls, "RecentSolveTimes")
	h := s.history(userID, p)
	return h[:min(limit, len(h))], nil
}

func (s *fakeStore) AllSolveTimes(_ context.Context, userID int64, p puzzle.Puzzle) ([]solve.Attempt, error) {
	s.calls = append(s.calls, "AllSolveTimes")
	return s.history(userID, p), nil
}

// InsertSolveTime stores the solve as newer than every solve before it, as
// the adapter's now() dates it.
func (s *fakeStore) InsertSolveTime(_ context.Context, userID int64, p puzzle.Puzzle, a solve.Attempt) (int64, error) {
	s.calls = append(s.calls, "InsertSolveTime")
	id := s.nextID
	s.nextID++
	a.ID, a.At = id, start.Add(time.Duration(id)*time.Minute)
	s.solves[id] = storedSolve{userID: userID, puzzle: p, attempt: a}
	return id, nil
}

func (s *fakeStore) GetSolveTime(_ context.Context, timeID int64) (solve.Attempt, int64, puzzle.Puzzle, bool, error) {
	s.calls = append(s.calls, "GetSolveTime")
	r, ok := s.solves[timeID]
	return r.attempt, r.userID, r.puzzle, ok, nil
}

func (s *fakeStore) UpdateSolveTime(_ context.Context, timeID int64, a solve.Attempt) error {
	s.calls = append(s.calls, "UpdateSolveTime")
	r := s.solves[timeID]
	r.attempt.Raw, r.attempt.Penalty = a.Raw, a.Penalty
	s.solves[timeID] = r
	return nil
}

func (s *fakeStore) DeleteSolveTime(_ context.Context, timeID int64) error {
	s.calls = append(s.calls, "DeleteSolveTime")
	delete(s.solves, timeID)
	return nil
}

func (s *fakeStore) GetUserStat(_ context.Context, userID int64, p puzzle.Puzzle) (solve.PersonalBests, error) {
	s.calls = append(s.calls, "GetUserStat")
	return s.stats[statKey{userID, p}], nil
}

func (s *fakeStore) UpsertUserStat(_ context.Context, userID int64, p puzzle.Puzzle, b solve.PersonalBests) error {
	s.calls = append(s.calls, "UpsertUserStat")
	s.stats[statKey{userID, p}] = b
	return nil
}

func (s *fakeStore) InsertDailySolve(_ context.Context, userID int64, d civil.Date, a solve.Attempt) error {
	s.calls = append(s.calls, "InsertDailySolve")
	k := dailyKey{userID, d}
	if _, dup := s.daily[k]; dup {
		return fmt.Errorf("fake: insert daily solve %s: %w", d, challenge.ErrAlreadyEntered)
	}
	s.daily[k] = a
	return nil
}

func (s *fakeStore) GetDailySolve(_ context.Context, userID int64, d civil.Date) (challenge.Entry, bool, error) {
	s.calls = append(s.calls, "GetDailySolve")
	a, ok := s.daily[dailyKey{userID, d}]
	if !ok {
		return challenge.Entry{}, false, nil
	}
	return challenge.Entry{UserID: userID, Date: d, Attempt: a}, true, nil
}

func (s *fakeStore) GetDailyScramble(_ context.Context, d civil.Date) (challenge.Daily, bool, error) {
	s.calls = append(s.calls, "GetDailyScramble")
	c, ok := s.dailies[d]
	return c, ok, nil
}

// InsertDailyScramble stores the challenge unless its date has one, as the
// adapter's ON CONFLICT DO NOTHING does.
func (s *fakeStore) InsertDailyScramble(_ context.Context, c challenge.Daily) (bool, error) {
	s.calls = append(s.calls, "InsertDailyScramble")
	if _, dup := s.dailies[c.Date]; dup {
		return false, nil
	}
	s.dailies[c.Date] = c
	return true, nil
}

// ActiveDailyReminders returns the reminders that are on, by ID, with their
// user's Discord ID, and badReminders.
func (s *fakeStore) ActiveDailyReminders(context.Context) ([]reminder.Active, []int64, error) {
	s.calls = append(s.calls, "ActiveDailyReminders")
	if s.reminderErr != nil {
		return nil, nil, s.reminderErr
	}
	var active []reminder.Active
	for _, u := range s.users {
		if r, ok := s.reminders[u.ID]; ok && r.Active {
			active = append(active, reminder.Active{Reminder: r, DiscordID: u.DiscordID})
		}
	}
	slices.SortFunc(active, func(a, b reminder.Active) int { return cmp.Compare(a.ID, b.ID) })
	return active, s.badReminders, nil
}

// MarkReminderSent marks the reminder. A context that has ended by then still
// gets the mark written, and then its error, as a database can commit an
// update whose answer the caller no longer waits for.
func (s *fakeStore) MarkReminderSent(ctx context.Context, reminderID int64, localDay civil.Date) error {
	s.calls = append(s.calls, "MarkReminderSent")
	if s.onMark != nil {
		s.onMark()
	}
	if s.markErr != nil {
		return s.markErr
	}
	for userID, r := range s.reminders {
		if r.ID == reminderID {
			r.LastSent = localDay
			s.reminders[userID] = r
		}
	}
	return ctx.Err()
}

// UpsertDailyReminder stores the reminder as the adapter does: turned on and
// never sent, keeping its ID when the user already has one.
func (s *fakeStore) UpsertDailyReminder(_ context.Context, userID int64, sch reminder.Schedule) error {
	s.calls = append(s.calls, "UpsertDailyReminder")
	if s.reminderErr != nil {
		return s.reminderErr
	}
	r, ok := s.reminders[userID]
	if !ok {
		r = reminder.Reminder{ID: s.nextID, UserID: userID}
		s.nextID++
	}
	r.Schedule, r.Active, r.LastSent = sch, true, civil.Date{}
	s.reminders[userID] = r
	return nil
}

func (s *fakeStore) GetDailyReminder(_ context.Context, userID int64) (reminder.Reminder, bool, error) {
	s.calls = append(s.calls, "GetDailyReminder")
	if s.reminderErr != nil {
		return reminder.Reminder{}, false, s.reminderErr
	}
	r, ok := s.reminders[userID]
	return r, ok, nil
}

func (s *fakeStore) DisableDailyReminder(_ context.Context, userID int64) (bool, error) {
	s.calls = append(s.calls, "DisableDailyReminder")
	if s.reminderErr != nil {
		return false, s.reminderErr
	}
	r, ok := s.reminders[userID]
	if ok {
		r.Active = false
		s.reminders[userID] = r
	}
	return ok, nil
}

// schedule parses a reminder schedule, failing the test if it doesn't.
func schedule(t *testing.T, hhmm, tz string) reminder.Schedule {
	t.Helper()
	s, err := reminder.ParseSchedule(hhmm, tz)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// fakeTx runs fn on the store and counts the transactions. When fn fails it
// puts the store's rows back as they were, as a rollback would.
type fakeTx struct {
	store *fakeStore
	count int
}

func (f *fakeTx) WithTx(_ context.Context, fn func(tx Store) error) error {
	f.count++
	s := f.store
	users, solves, stats, daily, reminders, nextID := maps.Clone(s.users), maps.Clone(s.solves), maps.Clone(s.stats), maps.Clone(s.daily), maps.Clone(s.reminders), s.nextID
	if err := fn(s); err != nil {
		s.users, s.solves, s.stats, s.daily, s.reminders, s.nextID = users, solves, stats, daily, reminders, nextID
		return err
	}
	return nil
}

// show prints a best for a test message: its duration, or "nil".
func show(d *time.Duration) string {
	if d == nil {
		return "nil"
	}
	return d.String()
}

// fakeScrambleSource answers with scramble, scrambles and err, and records
// what it was asked for.
type fakeScrambleSource struct {
	scramble  Scramble
	scrambles []string
	err       error

	calls  int
	puzzle puzzle.Puzzle
	countN int
}

func (f *fakeScrambleSource) One(_ context.Context, p puzzle.Puzzle) (Scramble, error) {
	f.calls++
	f.puzzle = p
	return f.scramble, f.err
}

func (f *fakeScrambleSource) Many(_ context.Context, p puzzle.Puzzle, n int) ([]string, error) {
	f.calls++
	f.puzzle, f.countN = p, n
	return f.scrambles, f.err
}

// fakeTrainerSource answers with res and err, and records what it was asked for.
type fakeTrainerSource struct {
	res TrainerCase
	err error

	gotSet, gotCase string
}

func (f *fakeTrainerSource) Case(_ context.Context, set, caseID string) (TrainerCase, error) {
	f.gotSet, f.gotCase = set, caseID
	return f.res, f.err
}

// fakeSolutionSource answers with solution and err, and records what it was
// asked for.
type fakeSolutionSource struct {
	solution string
	err      error

	puzzle   puzzle.Puzzle
	scramble string
}

func (f *fakeSolutionSource) Solution(_ context.Context, p puzzle.Puzzle, scramble string) (string, error) {
	f.puzzle, f.scramble = p, scramble
	return f.solution, f.err
}

// fakeSolutionChecker answers with solved and err, and records what it was
// asked to check.
type fakeSolutionChecker struct {
	solved bool
	err    error

	puzzle             puzzle.Puzzle
	scramble, solution string
}

func (f *fakeSolutionChecker) Check(_ context.Context, p puzzle.Puzzle, scramble, solution string) (bool, error) {
	f.puzzle, f.scramble, f.solution = p, scramble, solution
	return f.solved, f.err
}

// fakeNotifier records whom it reminded. errs makes the reminder to a Discord
// ID fail; onSend, when set, runs at the start of every call.
type fakeNotifier struct {
	errs   map[int64]error
	onSend func(ctx context.Context)
	sent   []int64
}

func (f *fakeNotifier) RemindDaily(ctx context.Context, discordID int64) error {
	if f.onSend != nil {
		f.onSend(ctx)
	}
	if err := f.errs[discordID]; err != nil {
		return err
	}
	f.sent = append(f.sent, discordID)
	return nil
}

// fakeMemberSource answers with guild and err, and records what it was asked.
type fakeMemberSource struct {
	guild Guild
	err   error

	calls    int
	gotGuild int64
}

func (f *fakeMemberSource) GuildMembers(_ context.Context, guildID int64) (Guild, error) {
	f.calls++
	f.gotGuild = guildID
	return f.guild, f.err
}

// fakeChallenges is a ChallengeRepo whose Leaderboard answers with standings
// and err, and records what it was asked. The embedded ChallengeRepo is nil,
// so any other method panics.
type fakeChallenges struct {
	ChallengeRepo

	standings []challenge.Standing
	err       error

	calls  int
	gotDay civil.Date
	gotIDs []int64
}

func (f *fakeChallenges) Leaderboard(_ context.Context, d civil.Date, discordIDs []int64) ([]challenge.Standing, error) {
	f.calls++
	f.gotDay, f.gotIDs = d, discordIDs
	return f.standings, f.err
}
