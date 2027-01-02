package usecase

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"math"
	"slices"
	"sync"
	"testing"
	"time"

	"cubecrafter/app/domain/challenge"
	"cubecrafter/app/domain/civil"
	"cubecrafter/app/domain/level"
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

// levelRoleKey is a user, by user_id, in a server.
type levelRoleKey struct{ userID, guildID int64 }

// levelRoleMark is what is stored about a user in a server: the role they were
// given, or 0 for not a member, and when.
type levelRoleMark struct {
	roleID int64
	at     time.Time
}

// fakeLevelRoleRepo is a LevelRoleRepo holding each server's roles in a map.
// A user's user_id is their Discord ID. upsertErr, when set, is what
// UpsertLevelRole returns, stateErr what GetLevelRoleState returns, memberErr
// what UpsertLevelRoleMember returns, and beginErr what
// MarkLevelRoleMemberUnfinished returns.
type fakeLevelRoleRepo struct {
	mu         sync.Mutex
	guilds     map[int64]map[level.Level]int64
	ao12       map[int64]*time.Duration // by user
	marks      map[levelRoleKey]levelRoleMark
	unfinished map[levelRoleKey]bool
	upsertErr  error
	stateErr   error
	memberErr  error
	beginErr   error
}

func (f *fakeLevelRoleRepo) GetLevelRoleState(_ context.Context, discordID int64) (LevelRoleState, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.stateErr != nil {
		return LevelRoleState{}, f.stateErr
	}
	state := LevelRoleState{UserID: discordID, Ao12: f.ao12[discordID]}
	for _, g := range slices.Sorted(maps.Keys(f.guilds)) {
		if len(f.guilds[g]) == 0 {
			continue
		}
		k := levelRoleKey{discordID, g}
		m := f.marks[k]
		state.Servers = append(state.Servers, LevelRoleServer{
			GuildID: g, Roles: maps.Clone(f.guilds[g]), Given: m.roleID, Checked: m.at, Unfinished: f.unfinished[k],
		})
	}
	return state, nil
}

func (f *fakeLevelRoleRepo) UpsertLevelRoleMember(ctx context.Context, userID, guildID, roleID int64, at time.Time) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := cmp.Or(ctx.Err(), f.memberErr); err != nil {
		return err
	}
	k := levelRoleKey{userID, guildID}
	f.marks[k] = levelRoleMark{roleID, at}
	delete(f.unfinished, k)
	return nil
}

func (f *fakeLevelRoleRepo) MarkLevelRoleMemberUnfinished(_ context.Context, userID, guildID int64, at time.Time) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.beginErr != nil {
		return f.beginErr
	}
	k := levelRoleKey{userID, guildID}
	if _, stored := f.marks[k]; !stored {
		f.marks[k] = levelRoleMark{at: at}
	}
	f.unfinished[k] = true
	return nil
}

func (f *fakeLevelRoleRepo) DeleteLevelRoleMember(_ context.Context, userID, guildID int64) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	k := levelRoleKey{userID, guildID}
	delete(f.marks, k)
	delete(f.unfinished, k)
	return nil
}

func (f *fakeLevelRoleRepo) DeleteLevelRoleMembers(_ context.Context, guildID int64) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	maps.DeleteFunc(f.marks, func(k levelRoleKey, _ levelRoleMark) bool { return k.guildID == guildID })
	return nil
}

func (f *fakeLevelRoleRepo) GetLevelRoles(_ context.Context, guildID int64) (map[level.Level]int64, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	roles := make(map[level.Level]int64)
	maps.Copy(roles, f.guilds[guildID])
	return roles, nil
}

func (f *fakeLevelRoleRepo) UpsertLevelRole(_ context.Context, guildID int64, l level.Level, roleID int64) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.upsertErr != nil {
		return f.upsertErr
	}
	if f.guilds[guildID] == nil {
		f.guilds[guildID] = make(map[level.Level]int64)
	}
	f.guilds[guildID][l] = roleID
	return nil
}

func (f *fakeLevelRoleRepo) DeleteLevelRole(_ context.Context, guildID, roleID int64) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	maps.DeleteFunc(f.guilds[guildID], func(_ level.Level, id int64) bool { return id == roleID })
	return nil
}

// fakeLevelRoleManager is one server's roles, below as in GuildRoles. A new
// role gets the next ID after lastID and goes below the bot's. The Nth create
// or delete, counted from 1, fails with failWith when N is failAt.
type fakeLevelRoleManager struct {
	noPermission bool
	below        map[int64]bool
	lastID       int64
	failAt       int
	failWith     error

	changes int           // creates and deletes asked for, the failed one included
	created []level.Level // in order
	deleted []int64       // in order
	lists   int
}

func (f *fakeLevelRoleManager) fail() error {
	f.changes++
	if f.changes == f.failAt {
		return f.failWith
	}
	return nil
}

func (f *fakeLevelRoleManager) GuildRoles(context.Context, int64) (GuildRoles, error) {
	f.lists++
	return GuildRoles{CanManage: !f.noPermission, Below: maps.Clone(f.below)}, nil
}

func (f *fakeLevelRoleManager) CreateLevelRole(_ context.Context, _ int64, l level.Level) (int64, error) {
	if err := f.fail(); err != nil {
		return 0, err
	}
	f.lastID++
	f.below[f.lastID] = true
	f.created = append(f.created, l)
	return f.lastID, nil
}

func (f *fakeLevelRoleManager) DeleteRole(_ context.Context, _, roleID int64) error {
	if err := f.fail(); err != nil {
		return err
	}
	delete(f.below, roleID)
	f.deleted = append(f.deleted, roleID)
	return nil
}

// fakeMemberRoles is a MemberRoleManager and a GuildRoleSource for any number
// of servers. Every call is recorded, such as "get 2" or "add 2 220" for server
// 2, then takes delay, or all the time its context has in the server hangs, and
// fails with that server's error, if it has one.
type fakeMemberRoles struct {
	mu       sync.Mutex
	members  map[levelRoleKey][]int64 // the roles of each member
	pending  map[levelRoleKey]bool    // members who haven't accepted the rules
	deleted  map[int64]bool           // roles an admin deleted
	tooHigh  map[int64]bool           // roles that aren't below the bot's
	noManage map[int64]bool           // servers where the bot lacks Manage Roles
	refuses  map[int64]bool           // servers that refuse changes for another reason
	errs     map[int64]error          // by server
	hangs    int64
	delay    time.Duration
	onCall   func(call string)
	calls    []string
	busy     int
	overlap  bool // two calls ran at once
}

// call records a call about a server and returns its error.
func (f *fakeMemberRoles) call(ctx context.Context, guildID int64, format string, args ...any) error {
	c := fmt.Sprintf(format, args...)
	f.mu.Lock()
	f.calls = append(f.calls, c)
	f.busy++
	f.overlap = f.overlap || f.busy > 1
	delay, hangs, onCall, err := f.delay, f.hangs == guildID, f.onCall, f.errs[guildID]
	f.mu.Unlock()
	defer func() {
		f.mu.Lock()
		defer f.mu.Unlock()
		f.busy--
	}()
	if onCall != nil {
		onCall(c)
	}
	if hangs {
		<-ctx.Done()
		return ctx.Err()
	}
	if delay > 0 {
		select {
		case <-time.After(delay):
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	return err
}

func (f *fakeMemberRoles) GuildMember(ctx context.Context, guildID, discordID int64) (GuildMember, error) {
	if err := f.call(ctx, guildID, "get %d", guildID); err != nil {
		return GuildMember{}, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	k := levelRoleKey{discordID, guildID}
	roles, ok := f.members[k]
	if !ok {
		return GuildMember{}, ErrUnknownMember
	}
	return GuildMember{RoleIDs: slices.Clone(roles), Pending: f.pending[k]}, nil
}

// GuildRoles makes two calls, as the real one does: the server's roles and the
// bot's own.
func (f *fakeMemberRoles) GuildRoles(ctx context.Context, guildID int64) (GuildRoles, error) {
	if err := errors.Join(f.call(ctx, guildID, "roles %d", guildID), f.call(ctx, guildID, "own %d", guildID)); err != nil {
		return GuildRoles{}, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	below := make(map[int64]bool)
	for _, l := range level.All() {
		if id := roleOf(guildID, l); !f.deleted[id] {
			below[id] = !f.tooHigh[id]
		}
	}
	return GuildRoles{CanManage: !f.noManage[guildID], Below: below}, nil
}

func (f *fakeMemberRoles) AddMemberRole(ctx context.Context, guildID, discordID, roleID int64) error {
	if err := f.call(ctx, guildID, "add %d %d", guildID, roleID); err != nil {
		return err
	}
	return f.change(guildID, discordID, roleID, func(roles []int64) []int64 { return append(roles, roleID) })
}

func (f *fakeMemberRoles) RemoveMemberRole(ctx context.Context, guildID, discordID, roleID int64) error {
	if err := f.call(ctx, guildID, "remove %d %d", guildID, roleID); err != nil {
		return err
	}
	return f.change(guildID, discordID, roleID, func(roles []int64) []int64 {
		return slices.DeleteFunc(roles, func(id int64) bool { return id == roleID })
	})
}

func (f *fakeMemberRoles) change(guildID, discordID, roleID int64, do func([]int64) []int64) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	k := levelRoleKey{discordID, guildID}
	roles, ok := f.members[k]
	switch {
	case !ok:
		return ErrUnknownMember
	case f.deleted[roleID]:
		return ErrUnknownRole
	case f.tooHigh[roleID], f.noManage[guildID], f.refuses[guildID]:
		return ErrMissingPermission
	}
	f.members[k] = do(slices.Clone(roles))
	return nil
}

// take returns the calls recorded since the last take.
func (f *fakeMemberRoles) take() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	calls := f.calls
	f.calls = nil
	return calls
}
