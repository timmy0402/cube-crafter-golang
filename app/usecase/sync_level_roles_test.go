package usecase

import (
	"cmp"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"cubecrafter/app/domain/level"
)

// cuberID is the user the level role checks are about.
const cuberID = 500

// roleOf is the ID of server g's role for l: 220 is sub-20 in server 2.
func roleOf(g int64, l level.Level) int64 { return g*100 + int64(l) }

// syncTest is a check with its fakes: servers 1 to on have level roles on.
type syncTest struct {
	*SyncLevelRoles
	repo    *fakeLevelRoleRepo
	discord *fakeMemberRoles
}

// newSyncTest puts the cuber in the servers memberOf, with a best Ao12 of
// ao12 seconds, or none for 0.
func newSyncTest(on int, ao12 float64, memberOf ...int64) *syncTest {
	st := &syncTest{
		repo: &fakeLevelRoleRepo{
			guilds: make(map[int64]map[level.Level]int64),
			ao12:   make(map[int64]*time.Duration),
			marks:  make(map[levelRoleKey]levelRoleMark), unfinished: make(map[levelRoleKey]bool),
		},
		discord: &fakeMemberRoles{
			members: make(map[levelRoleKey][]int64), pending: make(map[levelRoleKey]bool),
			deleted: make(map[int64]bool), tooHigh: make(map[int64]bool),
			noManage: make(map[int64]bool), refuses: make(map[int64]bool), errs: make(map[int64]error),
		},
	}
	for g := range int64(on) {
		roles := make(map[level.Level]int64)
		for _, l := range level.All() {
			roles[l] = roleOf(g+1, l)
		}
		st.repo.guilds[g+1] = roles
	}
	for _, g := range memberOf {
		st.join(cuberID, g)
	}
	st.setAo12(cuberID, ao12)
	st.SyncLevelRoles = NewSyncLevelRoles(st.repo, st.discord, st.discord, ClockFunc(time.Now))
	return st
}

// join puts a user in a server with one role of their own.
func (st *syncTest) join(userID, guildID int64, levelRoles ...int64) {
	st.discord.mu.Lock()
	defer st.discord.mu.Unlock()
	st.discord.members[levelRoleKey{userID, guildID}] = append([]int64{7}, levelRoles...)
}

// setAo12 sets a user's best Ao12 in seconds: 19.5 is sub-20.
func (st *syncTest) setAo12(userID int64, ao12 float64) {
	st.repo.mu.Lock()
	defer st.repo.mu.Unlock()
	st.repo.ao12[userID] = nil
	if ao12 != 0 {
		st.repo.ao12[userID] = new(secs(ao12))
	}
}

// rolesIn returns a user's level roles in a server.
func (st *syncTest) rolesIn(userID, guildID int64) []int64 {
	st.discord.mu.Lock()
	defer st.discord.mu.Unlock()
	return slices.DeleteFunc(slices.Clone(st.discord.members[levelRoleKey{userID, guildID}]), func(id int64) bool { return id == 7 })
}

// from is the cuber using the bot in a server, or in a DM for 0.
func (st *syncTest) from(guildID int64) SyncLevelRolesInput {
	st.discord.mu.Lock()
	defer st.discord.mu.Unlock()
	return SyncLevelRolesInput{DiscordID: cuberID, GuildID: guildID, RoleIDs: st.discord.members[levelRoleKey{cuberID, guildID}]}
}

// run checks the cuber, and fails the test unless the check made these calls.
func (st *syncTest) run(t *testing.T, from int64, wantCalls ...string) SyncLevelRolesResult {
	t.Helper()
	res, err := st.Execute(t.Context(), st.from(from))
	if err != nil {
		t.Fatal(err)
	}
	calls := st.discord.take()
	if !slices.Equal(calls, wantCalls) {
		t.Fatalf("calls = %q, want %q", calls, wantCalls)
	}
	if res.Calls != len(calls) {
		t.Errorf("result counts %d calls, want %d", res.Calls, len(calls))
	}
	return res
}

// wantRoles checks the cuber's level roles in a server.
func (st *syncTest) wantRoles(t *testing.T, guildID int64, want ...int64) {
	t.Helper()
	if got := st.rolesIn(cuberID, guildID); !slices.Equal(got, want) {
		t.Errorf("level roles in server %d = %v, want %v", guildID, got, want)
	}
}

// In the server the bot is used in, the roles come with the click: no lookup.
func TestSyncLevelRolesHere(t *testing.T) {
	tests := []struct {
		name  string
		ao12  float64
		has   []int64       // level roles the cuber has
		given int64         // what is stored, 0 for nothing
		gone  []level.Level // roles an admin deleted
		calls []string      // for server 1
		want  []int64       // level roles afterwards
		left  int           // level roles still stored for the server
	}{
		{name: "no level", ao12: 0},
		{name: "a first level", ao12: 19.5, calls: []string{"add 1 120"}, want: []int64{120}},
		{name: "nothing changed", ao12: 19.5, has: []int64{120}, given: 120, want: []int64{120}},
		{name: "has it already, not stored", ao12: 19.5, has: []int64{120}, want: []int64{120}},
		{name: "faster: added before the old one goes", ao12: 14.9, has: []int64{120}, given: 120,
			calls: []string{"add 1 115", "remove 1 120"}, want: []int64{115}},
		{name: "slower", ao12: 24.9, has: []int64{120}, given: 120, calls: []string{"add 1 125", "remove 1 120"}, want: []int64{125}},
		{name: "the level is gone", ao12: 0, has: []int64{120}, given: 120, calls: []string{"remove 1 120"}},
		{name: "taken away by hand", ao12: 19.5, given: 120, calls: []string{"add 1 120"}, want: []int64{120}},
		{name: "two left by a failure", ao12: 19.5, has: []int64{120, 125}, given: 125, calls: []string{"remove 1 125"}, want: []int64{120}},
		{name: "its role was deleted: the next slower one", ao12: 6.9, has: []int64{109}, given: 109, gone: []level.Level{7, 8},
			calls: []string{"add 1 107", "add 1 108"}, want: []int64{109}, left: 11},
		{name: "every role was deleted", ao12: 59, gone: []level.Level{60}, calls: []string{"add 1 160"}, left: 12},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			st := newSyncTest(1, tt.ao12)
			st.join(cuberID, 1, tt.has...)
			if tt.given != 0 {
				st.repo.marks[levelRoleKey{cuberID, 1}] = levelRoleMark{tt.given, time.Now()}
			}
			for _, l := range tt.gone {
				st.discord.deleted[roleOf(1, l)] = true
			}
			res := st.run(t, 1, tt.calls...)
			if len(res.Failed) != 0 || res.Halted != nil {
				t.Errorf("result = %+v, want no failure", res)
			}
			st.wantRoles(t, 1, tt.want...)
			if left := len(st.repo.guilds[1]); left != cmp.Or(tt.left, len(level.All())) {
				t.Errorf("%d level roles stored for the server, want %d", left, cmp.Or(tt.left, len(level.All())))
			}
			mark, stored := st.repo.marks[levelRoleKey{cuberID, 1}]
			if stored != (len(tt.want) == 1) || stored && mark.roleID != tt.want[0] {
				t.Errorf("stored %v (%v), want what the cuber has now, %v", mark.roleID, stored, tt.want)
			}
			if st.repo.unfinished[levelRoleKey{cuberID, 1}] {
				t.Error("still marked as unfinished")
			}
			// Whatever happened, a second check has nothing left to do.
			st.run(t, 1)
		})
	}
}

// The calls for 150 servers, about as many as the bot is in, with the cuber in
// three of them: a new level only concerns those three, and a check with
// nothing to change makes no call.
func TestSyncLevelRolesEveryServer(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		st := newSyncTest(150, 19.5, 1, 2, 3)
		count := func(prefix string, calls []string) (n int) {
			for _, c := range calls {
				if strings.HasPrefix(c, prefix) {
					n++
				}
			}
			return n
		}
		step := func(name string, from int64, wantGets, wantChanges int) []string {
			t.Helper()
			res, err := st.Execute(t.Context(), st.from(from))
			if err != nil || len(res.Failed) != 0 || res.Halted != nil {
				t.Fatalf("%s: %+v, %v; want no failure", name, res, err)
			}
			calls := st.discord.take()
			gets, changes := count("get ", calls), count("add ", calls)+count("remove ", calls)
			if gets != wantGets || changes != wantChanges {
				t.Fatalf("%s: %d lookups and %d changes, want %d and %d", name, gets, changes, wantGets, wantChanges)
			}
			return calls
		}

		first := step("the first check ever", 1, 149, 3)
		if first[0] != "add 1 120" {
			t.Errorf("first call = %q, want the server the bot was used in", first[0])
		}
		step("nothing changed", 1, 0, 0)
		step("nothing changed, from a DM", 0, 0, 0)

		st.setAo12(cuberID, 14.9)
		if got, want := step("a new level", 1, 2, 6), []string{"add 1 115", "remove 1 120", "get 2", "add 2 215", "remove 2 220"}; !slices.Equal(got[:5], want) {
			t.Errorf("a new level: calls start %q, want %q", got[:5], want)
		}
		for g := range int64(3) {
			st.wantRoles(t, g+1, roleOf(g+1, 15))
		}

		// The next day, the cuber may have joined the other servers. They did
		// join one.
		time.Sleep(24 * time.Hour)
		st.join(cuberID, 80)
		daily := step("a day later, still nothing new", 1, 147, 1)
		st.wantRoles(t, 80, 8015)
		if slices.Contains(daily, "get 2") {
			t.Error("asked again about a server where the cuber has their role")
		}
		step("asked today already", 1, 0, 0)

		// The level drops, from a DM.
		st.setAo12(cuberID, 0)
		step("no level left", 0, 4, 4)
		step("nothing to give", 0, 0, 0)
		time.Sleep(48 * time.Hour)
		step("nothing to give, days later", 0, 0, 0)
	})
}

// Someone who joined a server gets their role there at once when they use the
// bot in it, however recently they weren't a member.
func TestSyncLevelRolesJoinedSince(t *testing.T) {
	st := newSyncTest(2, 19.5, 1)
	st.run(t, 1, "add 1 120", "get 2")
	st.join(cuberID, 2)
	st.run(t, 1)
	st.run(t, 2, "add 2 220")
	st.wantRoles(t, 2, 220)
}

// A role created again has a new ID, so its members get it at their next
// check, from wherever.
func TestSyncLevelRolesRoleCreatedAgain(t *testing.T) {
	st := newSyncTest(1, 19.5, 1)
	st.run(t, 1, "add 1 120")
	st.repo.guilds[1][20] = 999
	st.join(cuberID, 1) // the old role is gone from the member too
	st.run(t, 0, "get 1", "add 1 999")
	st.run(t, 1)
}

// A server that fails doesn't stop the others, and only it is asked again.
func TestSyncLevelRolesOneFails(t *testing.T) {
	st := newSyncTest(3, 19.5, 1, 2, 3)
	st.discord.errs[2] = errors.New("discord: 503")
	res := st.run(t, 0, "get 1", "add 1 120", "get 2", "get 3", "add 3 320")
	if len(res.Failed) != 1 || !strings.Contains(res.Failed[0].Error(), "server 2: discord: 503") || res.Updated != 2 || res.Halted != nil {
		t.Errorf("result = %+v, want 2 updated and server 2's failure", res)
	}
	delete(st.discord.errs, 2)
	st.run(t, 0, "get 2", "add 2 220")
	st.run(t, 0)
}

// A server that refuses the bot is left alone for an hour, for everyone, or
// until level roles are set up there again. A refused change is only blamed on
// the server once the bot has seen that the role isn't the reason.
func TestSyncLevelRolesRefused(t *testing.T) {
	asked := []string{"add 1 120", "roles 1", "own 1"}
	tests := []struct {
		name    string
		refuse  func(d *fakeMemberRoles)
		allow   func(d *fakeMemberRoles)
		refusal error
		calls   []string // for server 1
	}{
		{"the bot was removed", func(d *fakeMemberRoles) { d.errs[1] = ErrUnknownGuild }, func(d *fakeMemberRoles) { clear(d.errs) },
			ErrUnknownGuild, []string{"add 1 120"}},
		{"no access", func(d *fakeMemberRoles) { d.errs[1] = ErrMissingPermission }, func(d *fakeMemberRoles) { clear(d.errs) },
			ErrMissingPermission, asked},
		{"no Manage Roles", func(d *fakeMemberRoles) { d.noManage[1] = true }, func(d *fakeMemberRoles) { clear(d.noManage) },
			ErrMissingPermission, asked},
		{"no Manage Roles, and the role is too high", func(d *fakeMemberRoles) { d.noManage[1], d.tooHigh[120] = true, true },
			func(d *fakeMemberRoles) { clear(d.noManage); clear(d.tooHigh) }, ErrMissingPermission, asked},
		{"another reason", func(d *fakeMemberRoles) { d.refuses[1] = true }, func(d *fakeMemberRoles) { clear(d.refuses) },
			ErrMissingPermission, asked},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				const other = 501
				st := newSyncTest(2, 19.5, 1, 2)
				st.join(other, 1)
				st.setAo12(other, 9.5)
				tt.refuse(st.discord)
				if res := st.run(t, 1, append(slices.Clone(tt.calls), "get 2", "add 2 220")...); len(res.Failed) != 1 || !errors.Is(res.Failed[0], tt.refusal) {
					t.Fatalf("failed = %v, want %v", res.Failed, tt.refusal)
				}
				st.run(t, 1)
				if _, err := st.Execute(t.Context(), SyncLevelRolesInput{DiscordID: other, GuildID: 1}); err != nil {
					t.Fatal(err)
				}
				if calls := st.discord.take(); !slices.Equal(calls, []string{"get 2"}) {
					t.Errorf("another user's calls = %q, want none for server 1", calls)
				}

				time.Sleep(time.Hour)
				st.run(t, 1, tt.calls...) // refused again
				st.run(t, 1)
				tt.allow(st.discord)
				st.run(t, 1)
				st.Resume(1)
				st.run(t, 1, "add 1 120")
				st.wantRoles(t, 1, 120)
			})
		})
	}
}

// A role that an admin moved above the bot's is left alone for an hour, and
// only it: members at other levels still get theirs.
func TestSyncLevelRolesTooHighToGive(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		const other = 501
		st := newSyncTest(1, 4.5)
		st.join(cuberID, 1, 120)
		st.repo.marks[levelRoleKey{cuberID, 1}] = levelRoleMark{120, time.Now()}
		st.join(other, 1)
		st.setAo12(other, 19.5)
		st.discord.tooHigh[105] = true

		refused := []string{"add 1 105", "roles 1", "own 1"}
		res := st.run(t, 1, refused...)
		if len(res.Failed) != 1 || errors.Is(res.Failed[0], ErrMissingPermission) || !strings.Contains(res.Failed[0].Error(), "server 1: role 105 isn't below the bot's highest") {
			t.Fatalf("failed = %v, want role 105 named and the server not blamed", res.Failed)
		}
		st.wantRoles(t, 1, 120) // keeps the old role meanwhile
		st.run(t, 1)
		st.run(t, 0)
		if _, err := st.Execute(t.Context(), SyncLevelRolesInput{DiscordID: other, GuildID: 1}); err != nil {
			t.Fatal(err)
		}
		if calls := st.discord.take(); !slices.Equal(calls, []string{"add 1 120"}) {
			t.Errorf("another user's calls = %q, want their own role given", calls)
		}

		// A level whose role the bot may give isn't held up by the other.
		st.setAo12(cuberID, 14.9)
		st.run(t, 1, "add 1 115", "remove 1 120")
		st.setAo12(cuberID, 4.5)
		st.run(t, 1)

		time.Sleep(time.Hour)
		st.run(t, 1, refused...)
		clear(st.discord.tooHigh)
		st.run(t, 1)
		st.Resume(1)
		st.run(t, 1, "add 1 105", "remove 1 115")
		st.wantRoles(t, 1, 105)
	})
}

// An old role that the bot can't take away doesn't hold up the new one. It
// goes once the bot may take it.
func TestSyncLevelRolesTooHighToTake(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		st := newSyncTest(1, 14.9)
		st.join(cuberID, 1, 120)
		st.repo.marks[levelRoleKey{cuberID, 1}] = levelRoleMark{120, time.Now()}
		st.discord.tooHigh[120] = true

		if res := st.run(t, 0, "get 1", "add 1 115", "remove 1 120", "roles 1", "own 1"); len(res.Failed) != 1 {
			t.Fatalf("failed = %v, want the refusal", res.Failed)
		}
		if res := st.run(t, 0, "get 1"); res.Waiting != 1 || res.Updated != 0 || len(res.Failed) != 0 {
			t.Errorf("while the role is left alone: %+v, want the server waiting", res)
		}
		st.setAo12(cuberID, 11.5)
		st.run(t, 0, "get 1", "add 1 112", "remove 1 115")
		st.wantRoles(t, 1, 120, 112)

		clear(st.discord.tooHigh)
		time.Sleep(time.Hour)
		if res := st.run(t, 0, "get 1", "remove 1 120"); res.Updated != 1 {
			t.Errorf("an hour later: %+v, want the server updated", res)
		}
		st.wantRoles(t, 1, 112)
		st.run(t, 0)
	})
}

// A change that fails halfway is taken up again even if the level is back to
// what it was by then, when what is stored looks right.
func TestSyncLevelRolesFailsHalfway(t *testing.T) {
	outage := errors.New("discord: 503")
	k := levelRoleKey{cuberID, 1}

	t.Run("the old role isn't taken away", func(t *testing.T) {
		st := newSyncTest(1, 14.9)
		st.join(cuberID, 1, 120)
		st.repo.marks[k] = levelRoleMark{120, time.Now()}
		st.discord.onCall = func(call string) {
			if call == "add 1 115" { // so what comes after it fails
				st.discord.mu.Lock()
				defer st.discord.mu.Unlock()
				st.discord.errs[1] = outage
			}
		}
		if res := st.run(t, 0, "get 1", "add 1 115", "remove 1 120"); len(res.Failed) != 1 || !errors.Is(res.Failed[0], outage) {
			t.Fatalf("failed = %v, want %v", res.Failed, outage)
		}
		st.wantRoles(t, 1, 120, 115)

		clear(st.discord.errs)
		st.setAo12(cuberID, 19.5) // the solve is deleted
		st.run(t, 0, "get 1", "remove 1 115")
		st.wantRoles(t, 1, 120)
		st.run(t, 0)
	})

	t.Run("a first role isn't stored", func(t *testing.T) {
		st := newSyncTest(1, 19.5, 1)
		st.repo.memberErr = errors.New("postgres: connection reset")
		if res := st.run(t, 0, "get 1", "add 1 120"); len(res.Failed) != 1 {
			t.Fatalf("failed = %v, want the store's error", res.Failed)
		}
		st.repo.memberErr = nil
		st.setAo12(cuberID, 0)
		st.run(t, 0, "get 1", "remove 1 120")
		st.wantRoles(t, 1)
		if _, stored := st.repo.marks[k]; stored {
			t.Error("something is stored about a member without a level role")
		}
		st.run(t, 0)
	})

	t.Run("nothing changes unless the mark is stored", func(t *testing.T) {
		st := newSyncTest(1, 19.5, 1)
		st.repo.beginErr = errors.New("postgres: connection reset")
		if res := st.run(t, 0, "get 1"); len(res.Failed) != 1 {
			t.Fatalf("failed = %v, want the mark's error", res.Failed)
		}
		st.wantRoles(t, 1)
	})
}

// A member who hasn't accepted a server's rules yet gets no role, since one
// may let them in without. They get it at their first check afterwards.
func TestSyncLevelRolesPending(t *testing.T) {
	st := newSyncTest(1, 19.5, 1)
	k := levelRoleKey{cuberID, 1}
	st.discord.pending[k] = true
	for range 2 { // nothing is stored, so each check asks again
		if res := st.run(t, 0, "get 1"); res.Waiting != 1 || res.Updated != 0 || len(res.Failed) != 0 {
			t.Errorf("result = %+v, want the server waiting", res)
		}
	}
	st.wantRoles(t, 1)
	if _, stored := st.repo.marks[k]; stored {
		t.Error("something is stored about a pending member")
	}

	delete(st.discord.pending, k)
	st.run(t, 0, "get 1", "add 1 120")
	st.wantRoles(t, 1, 120)
}

// A rate limit ends the check. What it didn't do waits for the next one.
func TestSyncLevelRolesRateLimited(t *testing.T) {
	st := newSyncTest(3, 19.5, 1, 2, 3)
	st.discord.errs[2] = fmt.Errorf("discord: 429: %w", ErrRateLimited)
	res := st.run(t, 0, "get 1", "add 1 120", "get 2")
	if !errors.Is(res.Halted, ErrRateLimited) || res.Updated != 1 || res.Left != 2 || len(res.Failed) != 0 {
		t.Errorf("result = %+v, want 1 updated, 2 left, halted by the rate limit", res)
	}
	delete(st.discord.errs, 2)
	st.run(t, 0, "get 2", "add 2 220", "get 3", "add 3 320")
}

// A server that doesn't answer costs its own 10 seconds.
func TestSyncLevelRolesServerLimit(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		st := newSyncTest(2, 19.5, 1, 2)
		st.discord.hangs = 1
		start := time.Now()
		res := st.run(t, 0, "get 1", "get 2", "add 2 220")
		if took := time.Since(start); took != 10*time.Second {
			t.Errorf("took %v, want 10s", took)
		}
		if len(res.Failed) != 1 || res.Updated != 1 || res.Halted != nil {
			t.Errorf("result = %+v, want server 1 failed and server 2 updated", res)
		}
	})
}

// At half a second a call, 150 servers don't fit in the minute a check has.
// The next check does the rest.
func TestSyncLevelRolesCheckLimit(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		st := newSyncTest(150, 19.5)
		st.discord.delay = 500 * time.Millisecond
		start := time.Now()
		res, err := st.Execute(t.Context(), st.from(0))
		if err != nil {
			t.Fatal(err)
		}
		if took := time.Since(start); took != time.Minute {
			t.Errorf("took %v, want a minute", took)
		}
		if res.Halted == nil || res.Updated < 118 || res.Updated+len(res.Failed)+res.Left != 150 {
			t.Fatalf("result = %+v, want about 120 updated and the rest left", res)
		}
		again, err := st.Execute(t.Context(), st.from(0))
		if err != nil || again.Halted != nil || again.Updated != 150-res.Updated {
			t.Errorf("second check = %+v, %v; want the other %d updated", again, err, 150-res.Updated)
		}
	})
}

// Shutdown lets the server in progress finish, both role changes, and starts
// no other.
func TestSyncLevelRolesStop(t *testing.T) {
	st := newSyncTest(3, 14.9)
	for g := range int64(3) {
		st.join(cuberID, g+1, roleOf(g+1, 20))
	}
	st.discord.onCall = func(call string) {
		if call == "add 1 115" {
			st.Stop()
		}
	}
	res := st.run(t, 0, "get 1", "add 1 115", "remove 1 120")
	if !errors.Is(res.Halted, ErrLevelRolesStopped) || res.Updated != 1 || res.Left != 2 {
		t.Errorf("result = %+v, want 1 updated, 2 left, stopped", res)
	}
	if res := st.run(t, 0); !errors.Is(res.Halted, ErrLevelRolesStopped) {
		t.Errorf("a check after Stop = %+v, want it stopped", res)
	}
}

// A second solve during a check doesn't start another: the first check runs
// again, and sees the level as it is by then.
func TestSyncLevelRolesDuringACheck(t *testing.T) {
	st := newSyncTest(2, 19.5, 1, 2)
	st.discord.onCall = func(call string) {
		if call != "add 1 120" {
			return
		}
		st.setAo12(cuberID, 14.9)
		if res, err := st.Execute(t.Context(), st.from(1)); err != nil || res.Calls != 0 {
			t.Errorf("a check during a check = %+v, %v; want it to return at once", res, err)
		}
	}
	st.run(t, 1, "add 1 120", "get 2", "add 2 220",
		"get 1", "add 1 115", "remove 1 120", "get 2", "add 2 215", "remove 2 220")
	st.run(t, 1)
}

// Two users' checks take turns, one with nothing to do doesn't wait for its
// turn, and shutdown ends the wait.
func TestSyncLevelRolesTakeTurns(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		const second, third, idle = 501, 502, 503
		st := newSyncTest(5, 19.5, 1, 2)
		for _, u := range []int64{second, third} {
			st.join(u, 1)
			st.setAo12(u, 9.5)
		}
		st.discord.delay = time.Second

		var halted error
		go func() { _, _ = st.Execute(t.Context(), SyncLevelRolesInput{DiscordID: cuberID}) }() // 7 s
		synctest.Wait()
		go func() { _, _ = st.Execute(t.Context(), SyncLevelRolesInput{DiscordID: second}) }() // 6 s
		synctest.Wait()

		start := time.Now()
		if _, err := st.Execute(t.Context(), SyncLevelRolesInput{DiscordID: idle}); err != nil || time.Since(start) != 0 {
			t.Errorf("a check with nothing to do took %v, %v; want no wait", time.Since(start), err)
		}
		time.Sleep(8 * time.Second) // the second user's turn
		go func() {
			res, _ := st.Execute(t.Context(), SyncLevelRolesInput{DiscordID: third})
			halted = res.Halted
		}()
		synctest.Wait()
		st.Stop()
		synctest.Wait()
		if !errors.Is(halted, ErrLevelRolesStopped) {
			t.Errorf("the waiting check halted with %v, want ErrLevelRolesStopped", halted)
		}
		time.Sleep(10 * time.Second)
		if st.discord.overlap {
			t.Error("two checks called Discord at once")
		}
	})
}

// A failed first read is the check's error, and the next check runs.
func TestSyncLevelRolesReadFails(t *testing.T) {
	st := newSyncTest(1, 19.5, 1)
	st.repo.stateErr = errors.New("postgres: connection reset")
	if _, err := st.Execute(t.Context(), st.from(1)); !errors.Is(err, st.repo.stateErr) {
		t.Fatalf("err = %v, want the read's", err)
	}
	st.repo.stateErr = nil
	st.run(t, 1, "add 1 120")
}

// Servers where the cuber has a level role come before those never checked, so
// a check that runs out of time does the likely ones first.
func TestSyncLevelRolesOrder(t *testing.T) {
	st := newSyncTest(4, 14.9, 3)
	st.join(cuberID, 3, roleOf(3, 20))
	st.repo.marks[levelRoleKey{cuberID, 3}] = levelRoleMark{roleOf(3, 20), time.Now()}
	st.join(cuberID, 4)
	st.run(t, 4, "add 4 415", "get 3", "add 3 315", "remove 3 320", "get 1", "get 2")
}

// A member who leaves while their roles are changed is stored as not a member,
// and isn't asked about again today.
func TestSyncLevelRolesLeavesMidway(t *testing.T) {
	for _, leaveAt := range []string{"add 1 115", "remove 1 120"} {
		t.Run(leaveAt, func(t *testing.T) {
			st := newSyncTest(1, 14.9)
			st.join(cuberID, 1, 120)
			st.repo.marks[levelRoleKey{cuberID, 1}] = levelRoleMark{120, time.Now()}
			st.discord.onCall = func(call string) {
				if call == leaveAt {
					st.discord.mu.Lock()
					defer st.discord.mu.Unlock()
					delete(st.discord.members, levelRoleKey{cuberID, 1})
				}
			}
			res, err := st.Execute(t.Context(), st.from(0))
			if calls := st.discord.take(); err != nil || len(res.Failed) != 0 || calls[len(calls)-1] != leaveAt {
				t.Fatalf("Execute = %+v, %v after %q; want no failure, ending with %q", res, err, calls, leaveAt)
			}
			if mark := st.repo.marks[levelRoleKey{cuberID, 1}]; mark.roleID != 0 || mark.at.IsZero() {
				t.Errorf("stored %+v, want not a member", mark)
			}
			st.run(t, 0)
		})
	}
}

// The old role was deleted between the lookup and its removal: it is
// forgotten, and the member is done.
func TestSyncLevelRolesOldRoleDeleted(t *testing.T) {
	st := newSyncTest(1, 14.9)
	st.join(cuberID, 1, 120)
	st.discord.deleted[120] = true
	res := st.run(t, 0, "get 1", "add 1 115", "remove 1 120")
	if len(res.Failed) != 0 || res.Updated != 1 {
		t.Errorf("result = %+v, want the server updated", res)
	}
	if _, kept := st.repo.guilds[1][20]; kept {
		t.Error("the deleted role is still stored")
	}
	if mark := st.repo.marks[levelRoleKey{cuberID, 1}]; mark.roleID != 115 {
		t.Errorf("stored role %d, want 115", mark.roleID)
	}
}
