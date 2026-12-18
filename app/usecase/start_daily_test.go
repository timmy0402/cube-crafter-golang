package usecase

import (
	"context"
	"errors"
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

// The UTC dates around eveningInPacific (20:00 on Dec 13 in UTC-8): today's
// challenge is Dec 14's.
var (
	dailyToday     = civil.Date{Year: 2026, Month: time.December, Day: 14}
	dailyYesterday = civil.Date{Year: 2026, Month: time.December, Day: 13}
)

// todaysDaily is the challenge stored for dailyToday.
var todaysDaily = challenge.Daily{Date: dailyToday, Puzzle: puzzle.Cube3, Scramble: "R U R' U'", Image: "iVBOR-today"}

// dailyStore is a store with today's and yesterday's challenges.
func dailyStore() *fakeStore {
	s := newFakeStore()
	s.dailies[dailyToday] = todaysDaily
	s.dailies[dailyYesterday] = challenge.Daily{Date: dailyYesterday, Puzzle: puzzle.Cube3, Scramble: "F2 B2", Image: "iVBOR-yesterday"}
	return s
}

func startDaily(s Store) *StartDaily {
	return NewStartDaily(s, s, s, fixedClock(eveningInPacific))
}

func TestStartDaily(t *testing.T) {
	withUser := func(setup func(s *fakeStore, u user.User)) func(*fakeStore) {
		return func(s *fakeStore) { setup(s, s.addUser(500, "cuber")) }
	}
	withReminder := func(active bool) func(*fakeStore) {
		return withUser(func(s *fakeStore, u user.User) {
			s.reminders[u.ID] = reminder.Reminder{ID: 7, UserID: u.ID, Schedule: schedule(t, "09:00", "Europe/London"), Active: active}
		})
	}
	tests := []struct {
		name      string
		setup     func(s *fakeStore)
		wantOffer bool
		wantCalls []string
	}{
		// Only reads: no user row is created for someone who has none.
		{"no user row", func(*fakeStore) {}, true, []string{"GetUser", "GetDailyScramble"}},
		{"no reminder", withUser(func(*fakeStore, user.User) {}), true, []string{"GetUser", "GetDailySolve", "GetDailyScramble", "GetDailyReminder"}},
		{"a reminder on", withReminder(true), false, []string{"GetUser", "GetDailySolve", "GetDailyScramble", "GetDailyReminder"}},
		// Turning it off is a choice the offer respects.
		{"a reminder off", withReminder(false), false, []string{"GetUser", "GetDailySolve", "GetDailyScramble", "GetDailyReminder"}},
		// Yesterday's entry doesn't stop today's.
		{"entered yesterday", withUser(func(s *fakeStore, u user.User) {
			s.daily[dailyKey{u.ID, dailyYesterday}] = solve.Attempt{Raw: secs(10)}
		}), true, []string{"GetUser", "GetDailySolve", "GetDailyScramble", "GetDailyReminder"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := dailyStore()
			tt.setup(s)

			res, err := startDaily(s).Execute(t.Context(), 500)
			if err != nil {
				t.Fatal(err)
			}
			if res.Entered {
				t.Fatalf("Entered with %+v, want today's challenge", res.Entry)
			}
			// Today is the UTC date, already Dec 14 at 20:00 in UTC-8.
			if res.Daily != todaysDaily {
				t.Errorf("Daily = %+v, want today's %+v", res.Daily, todaysDaily)
			}
			if res.OfferReminder != tt.wantOffer {
				t.Errorf("OfferReminder = %v, want %v", res.OfferReminder, tt.wantOffer)
			}
			if !slices.Equal(s.calls, tt.wantCalls) {
				t.Errorf("calls = %v, want %v", s.calls, tt.wantCalls)
			}
		})
	}
}

// A user who already entered today gets their entry, and nothing else is read.
func TestStartDailyAlreadyEntered(t *testing.T) {
	s := dailyStore()
	u := s.addUser(500, "cuber")
	entered := solve.Attempt{Raw: secs(12.34), Penalty: solve.PenaltyPlus2}
	s.daily[dailyKey{u.ID, dailyToday}] = entered

	res, err := startDaily(s).Execute(t.Context(), 500)
	if err != nil {
		t.Fatal(err)
	}
	want := challenge.Entry{UserID: u.ID, Date: dailyToday, Attempt: entered}
	if !res.Entered || res.Entry != want {
		t.Errorf("Entered %v with %+v, want %+v", res.Entered, res.Entry, want)
	}
	if res.Daily != (challenge.Daily{}) || res.OfferReminder {
		t.Errorf("Daily = %+v, OfferReminder = %v; want neither for an entered user", res.Daily, res.OfferReminder)
	}
	if want := []string{"GetUser", "GetDailySolve"}; !slices.Equal(s.calls, want) {
		t.Errorf("calls = %v, want %v", s.calls, want)
	}
}

func TestStartDailyNoScramble(t *testing.T) {
	tests := []struct {
		name      string
		setup     func(s *fakeStore)
		wantCalls []string
	}{
		{"no user row", func(*fakeStore) {}, []string{"GetUser", "GetDailyScramble"}},
		// The reminder isn't read when there is no daily to offer it under.
		{"a user", func(s *fakeStore) { s.addUser(500, "cuber") }, []string{"GetUser", "GetDailySolve", "GetDailyScramble"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := newFakeStore()
			// Only yesterday's challenge exists.
			s.dailies[dailyYesterday] = challenge.Daily{Date: dailyYesterday, Puzzle: puzzle.Cube3, Scramble: "F2 B2"}
			tt.setup(s)

			res, err := startDaily(s).Execute(t.Context(), 500)
			if !errors.Is(err, ErrNoDailyScramble) {
				t.Fatalf("err = %v, want ErrNoDailyScramble", err)
			}
			if res != (StartDailyResult{}) {
				t.Errorf("result = %+v, want none", res)
			}
			if !slices.Equal(s.calls, tt.wantCalls) {
				t.Errorf("calls = %v, want %v", s.calls, tt.wantCalls)
			}
		})
	}
}

// failingStore is a fakeStore whose read named failOn returns err.
type failingStore struct {
	*fakeStore
	failOn string
	err    error
}

func (f failingStore) GetUser(ctx context.Context, discordID int64) (user.User, bool, error) {
	if f.failOn == "GetUser" {
		return user.User{}, false, f.err
	}
	return f.fakeStore.GetUser(ctx, discordID)
}

func (f failingStore) GetDailySolve(ctx context.Context, userID int64, d civil.Date) (challenge.Entry, bool, error) {
	if f.failOn == "GetDailySolve" {
		return challenge.Entry{}, false, f.err
	}
	return f.fakeStore.GetDailySolve(ctx, userID, d)
}

func (f failingStore) GetDailyScramble(ctx context.Context, d civil.Date) (challenge.Daily, bool, error) {
	if f.failOn == "GetDailyScramble" {
		return challenge.Daily{}, false, f.err
	}
	return f.fakeStore.GetDailyScramble(ctx, d)
}

func (f failingStore) GetDailyReminder(ctx context.Context, userID int64) (reminder.Reminder, bool, error) {
	if f.failOn == "GetDailyReminder" {
		return reminder.Reminder{}, false, f.err
	}
	return f.fakeStore.GetDailyReminder(ctx, userID)
}

// A failed read fails the command, the reminder's included.
func TestStartDailyReadFails(t *testing.T) {
	for _, method := range []string{"GetUser", "GetDailySolve", "GetDailyScramble", "GetDailyReminder"} {
		t.Run(method, func(t *testing.T) {
			s := dailyStore()
			s.addUser(500, "cuber")
			broken := errors.New("postgres: " + method + ": connection reset")

			res, err := startDaily(failingStore{fakeStore: s, failOn: method, err: broken}).Execute(t.Context(), 500)
			if !errors.Is(err, broken) {
				t.Fatalf("err = %v, want the read's error", err)
			}
			if res != (StartDailyResult{}) {
				t.Errorf("result = %+v, want none", res)
			}
		})
	}
}
