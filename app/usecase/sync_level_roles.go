package usecase

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"sync"
	"time"

	"cubecrafter/app/domain/level"
)

const (
	// levelRoleServerLimit bounds the work on one server. Shutdown doesn't cut
	// that work short, so this is also the longest a check makes it wait.
	levelRoleServerLimit = 10 * time.Second
	// levelRoleCheckLimit bounds the work on all of a user's servers. The
	// servers it doesn't reach wait for the user's next check.
	levelRoleCheckLimit = time.Minute
	// levelRoleRest is how long a server that refused the bot is left alone.
	levelRoleRest = time.Hour
	// notMemberFor is how long a user who wasn't in a server is taken not to
	// be in it.
	notMemberFor = 24 * time.Hour
)

// ErrLevelRolesStopped is why a check halted when Stop was called.
var ErrLevelRolesStopped = errors.New("usecase: level role checks stopped for shutdown")

// SyncLevelRoles gives a user the role of their 3x3 level in every server that
// has level roles on and that they are in, in place of the role of their old
// level.
//
// What it did in each server is stored, and Discord is only asked about the
// servers where that differs from what the user should have now. So a check
// after a solve that changes nothing makes no call, and a server that failed
// or wasn't reached is taken up by the next check.
type SyncLevelRoles struct {
	repo    LevelRoleRepo
	members MemberRoleManager
	clock   Clock

	turn    chan struct{}   // full while a check changes roles: one at a time
	stopped context.Context // done once Stop is called
	stop    context.CancelFunc

	mu sync.Mutex
	// checking holds the Discord ID of each user being checked: true once
	// another check was asked for meanwhile.
	checking map[int64]bool
	resting  map[int64]time.Time // when each server left alone may be tried again
}

// NewSyncLevelRoles returns the use case. Only one may run: it keeps the
// checks from overlapping.
func NewSyncLevelRoles(repo LevelRoleRepo, members MemberRoleManager, clock Clock) *SyncLevelRoles {
	stopped, stop := context.WithCancel(context.Background())
	return &SyncLevelRoles{
		repo: repo, members: members, clock: clock,
		turn: make(chan struct{}, 1), stopped: stopped, stop: stop,
		checking: make(map[int64]bool), resting: make(map[int64]time.Time),
	}
}

// Stop ends every check once the server it is working on is done, and lets no
// other start one. It may be called more than once.
func (uc *SyncLevelRoles) Stop() { uc.stop() }

// Resume lets the next check use a server that was being left alone.
func (uc *SyncLevelRoles) Resume(guildID int64) {
	uc.mu.Lock()
	defer uc.mu.Unlock()
	delete(uc.resting, guildID)
}

// SyncLevelRolesInput is the user, and the server they just used the bot in
// with the roles they have there. GuildID is 0 in a direct message.
type SyncLevelRolesInput struct {
	DiscordID int64
	GuildID   int64
	RoleIDs   []int64
}

// SyncLevelRolesResult says what a check did. A server in Failed or Left is
// taken up again by the user's next check.
type SyncLevelRolesResult struct {
	Updated int     // servers brought up to date
	Calls   int     // calls made to Discord
	Failed  []error // one for each server that failed, naming it
	// Halted, when set, is why the check ended before its last server: a rate
	// limit, the time limit, or shutdown. Left counts the servers not done.
	Halted error
	Left   int
}

// Execute checks the user's level role in every server. Call it after a solve
// was saved, never inside the transaction. While a check of the same user is
// running it returns at once, and that check runs again when it is done.
//
// One server failing doesn't stop the others. One that refuses the bot is left
// alone for an hour, or until Resume. The error is only for a failed first
// read.
func (uc *SyncLevelRoles) Execute(ctx context.Context, in SyncLevelRolesInput) (SyncLevelRolesResult, error) {
	var res SyncLevelRolesResult
	if !uc.begin(in.DiscordID) {
		return res, nil
	}
	ended := false
	defer func() {
		if !ended { // an early return, or a panic
			uc.abandon(in.DiscordID)
		}
	}()
	for {
		if err := uc.check(ctx, in, &res); err != nil || res.Halted != nil {
			return res, err
		}
		if ended = uc.end(in.DiscordID); ended {
			return res, nil
		}
		// The roles that came with the click are out of date by now.
		in = SyncLevelRolesInput{DiscordID: in.DiscordID}
	}
}

// begin reports whether the caller is to check the user. If a check is running
// already, it is asked to run again instead.
func (uc *SyncLevelRoles) begin(discordID int64) bool {
	uc.mu.Lock()
	defer uc.mu.Unlock()
	if _, running := uc.checking[discordID]; running {
		uc.checking[discordID] = true
		return false
	}
	uc.checking[discordID] = false
	return true
}

// end ends the user's check, unless it was asked to run again.
func (uc *SyncLevelRoles) end(discordID int64) bool {
	uc.mu.Lock()
	defer uc.mu.Unlock()
	if uc.checking[discordID] {
		uc.checking[discordID] = false
		return false
	}
	delete(uc.checking, discordID)
	return true
}

// abandon ends the user's check, whatever was asked for meanwhile.
func (uc *SyncLevelRoles) abandon(discordID int64) {
	uc.mu.Lock()
	defer uc.mu.Unlock()
	delete(uc.checking, discordID)
}

// check goes once through the servers that need something, and adds what it
// did to res.
func (uc *SyncLevelRoles) check(ctx context.Context, in SyncLevelRolesInput, res *SyncLevelRolesResult) error {
	state, err := uc.repo.GetLevelRoleState(ctx, in.DiscordID)
	if err != nil {
		return err
	}
	l := level.Of(state.Ao12)
	todo := uc.outdated(l, state.Servers, in)
	if len(todo) == 0 {
		return nil
	}

	select {
	case uc.turn <- struct{}{}:
		defer func() { <-uc.turn }()
	case <-uc.stopped.Done():
	case <-ctx.Done():
	}
	ctx, cancel := context.WithTimeout(ctx, levelRoleCheckLimit)
	defer cancel()
	for i, s := range todo {
		halt := ctx.Err()
		if uc.stopped.Err() != nil {
			halt = ErrLevelRolesStopped
		}
		if halt != nil {
			res.Halted, res.Left = halt, len(todo)-i
			return nil
		}
		m := member{uc: uc, state: state, server: s, in: in, res: res}
		err := m.sync(ctx, l)
		switch {
		case err == nil:
			res.Updated++
			continue
		case errors.Is(err, ErrRateLimited):
			// The next servers would likely fare the same.
			res.Halted, res.Left = fmt.Errorf("server %d: %w", s.GuildID, err), len(todo)-i
			return nil
		case errors.Is(err, ErrMissingPermission), errors.Is(err, ErrUnknownGuild):
			uc.rest(s.GuildID)
		}
		res.Failed = append(res.Failed, fmt.Errorf("server %d: %w", s.GuildID, err))
	}
	return nil
}

// rest leaves a server alone for a while.
func (uc *SyncLevelRoles) rest(guildID int64) {
	uc.mu.Lock()
	defer uc.mu.Unlock()
	uc.resting[guildID] = uc.clock.Now().Add(levelRoleRest)
}

// outdated returns the servers where a user at level l needs something, in
// this order: the one they are using the bot in, those where they have a level
// role, those never checked, and those they weren't in, longest ago first.
func (uc *SyncLevelRoles) outdated(l level.Level, servers []LevelRoleServer, in SyncLevelRolesInput) []LevelRoleServer {
	now := uc.clock.Now()
	uc.mu.Lock()
	maps.DeleteFunc(uc.resting, func(_ int64, until time.Time) bool { return !now.Before(until) })
	resting := maps.Clone(uc.resting)
	uc.mu.Unlock()

	var todo []LevelRoleServer
	for _, s := range servers {
		if _, rests := resting[s.GuildID]; rests {
			continue
		}
		want, stored := s.role(l), !s.Checked.IsZero()
		var upToDate bool
		switch {
		case s.GuildID == in.GuildID:
			upToDate = s.Given == want && stored == (want != 0) && slices.Equal(s.levelRolesIn(in.RoleIDs), roleSet(want))
		case stored && s.Given == 0:
			upToDate = want == 0 || now.Before(s.Checked.Add(notMemberFor))
		default:
			upToDate = s.Given == want
		}
		if !upToDate {
			todo = append(todo, s)
		}
	}
	rank := func(s LevelRoleServer) int {
		switch {
		case s.GuildID == in.GuildID:
			return 0
		case s.Given != 0:
			return 1
		}
		return 2
	}
	slices.SortStableFunc(todo, func(a, b LevelRoleServer) int {
		return cmp.Or(cmp.Compare(rank(a), rank(b)), a.Checked.Compare(b.Checked))
	})
	return todo
}

// role returns the role the server gives for l: its own, or that of the
// closest slower level the server still has a role for. 0 is none.
func (s LevelRoleServer) role(l level.Level) int64 { return s.Roles[l.BestOf(maps.Keys(s.Roles))] }

// levelRolesIn returns which of roleIDs are the server's level roles.
func (s LevelRoleServer) levelRolesIn(roleIDs []int64) []int64 {
	var found []int64
	for _, l := range slices.Sorted(maps.Keys(s.Roles)) {
		if slices.Contains(roleIDs, s.Roles[l]) {
			found = append(found, s.Roles[l])
		}
	}
	return found
}

// roleSet is the only level role a member should have: none for 0.
func roleSet(roleID int64) []int64 {
	if roleID == 0 {
		return nil
	}
	return []int64{roleID}
}

// member is the user in one server.
type member struct {
	uc     *SyncLevelRoles
	state  LevelRoleState
	server LevelRoleServer
	in     SyncLevelRolesInput
	res    *SyncLevelRolesResult
}

// sync gives the member the role of level l, then takes their other level
// roles away, and stores the outcome. In that order, a failure halfway leaves
// them two level roles, not none. A role that an admin deleted is forgotten,
// and the closest slower one given.
func (m member) sync(ctx context.Context, l level.Level) error {
	ctx, cancel := context.WithTimeout(ctx, levelRoleServerLimit)
	defer cancel()

	have, err := m.roles(ctx)
	if errors.Is(err, ErrUnknownMember) {
		return m.store(ctx, 0, false)
	}
	if err != nil {
		return err
	}

	want := m.server.role(l)
	for want != 0 && !slices.Contains(have, want) {
		m.res.Calls++
		err := m.uc.members.AddMemberRole(ctx, m.server.GuildID, m.in.DiscordID, want)
		if err == nil {
			break
		}
		if errors.Is(err, ErrUnknownMember) { // left just now
			return m.store(ctx, 0, false)
		}
		if !errors.Is(err, ErrUnknownRole) {
			return err
		}
		if err := m.forget(ctx, want); err != nil {
			return err
		}
		want = m.server.role(l)
	}

	for _, id := range m.server.levelRolesIn(have) {
		if id == want {
			continue
		}
		m.res.Calls++
		err := m.uc.members.RemoveMemberRole(ctx, m.server.GuildID, m.in.DiscordID, id)
		switch {
		case errors.Is(err, ErrUnknownMember):
			return m.store(ctx, 0, false)
		case errors.Is(err, ErrUnknownRole):
			err = m.forget(ctx, id)
		}
		if err != nil {
			return err
		}
	}
	return m.store(ctx, want, true)
}

// roles returns the member's roles: those that came with their click, or
// Discord's answer.
func (m member) roles(ctx context.Context) ([]int64, error) {
	if m.server.GuildID == m.in.GuildID {
		return m.in.RoleIDs, nil
	}
	m.res.Calls++
	return m.uc.members.MemberRoles(ctx, m.server.GuildID, m.in.DiscordID)
}

// forget drops a level role that no longer exists.
func (m member) forget(ctx context.Context, roleID int64) error {
	maps.DeleteFunc(m.server.Roles, func(_ level.Level, id int64) bool { return id == roleID })
	return m.uc.repo.DeleteLevelRole(ctx, m.server.GuildID, roleID)
}

// store records the role the member now has, or that the user isn't a member.
// Nothing is kept about a member without a level role.
func (m member) store(ctx context.Context, roleID int64, isMember bool) error {
	if isMember && roleID == 0 {
		return m.uc.repo.DeleteLevelRoleMember(ctx, m.state.UserID, m.server.GuildID)
	}
	return m.uc.repo.UpsertLevelRoleMember(ctx, m.state.UserID, m.server.GuildID, roleID, m.uc.clock.Now())
}
