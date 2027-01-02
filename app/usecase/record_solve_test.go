package usecase

import (
	"errors"
	"slices"
	"testing"

	"cubecrafter/app/domain/challenge"
	"cubecrafter/app/domain/civil"
	"cubecrafter/app/domain/level"
	"cubecrafter/app/domain/puzzle"
	"cubecrafter/app/domain/solve"
)

// timed is a stopped solve for a test: its time in seconds and its penalty.
type timed struct {
	secs    float64
	penalty solve.Penalty
}

func done(s float64) timed  { return timed{s, solve.PenaltyNone} }
func plus2(s float64) timed { return timed{s, solve.PenaltyPlus2} }
func dnf(s float64) timed   { return timed{s, solve.PenaltyDNF} }

// attempt builds the attempt the timer would hand over.
func (tt timed) attempt(t *testing.T) solve.Attempt {
	t.Helper()
	a, err := solve.NewAttempt(secs(tt.secs), tt.penalty)
	if err != nil {
		t.Fatal(err)
	}
	return a
}

// storeWithHistory returns a store whose user 500 has these 3x3 solves, oldest
// first, and the bests they give, as earlier writes would have stored them.
func storeWithHistory(prior ...timed) (*fakeStore, int64) {
	s := newFakeStore()
	u := s.addUser(500, "cuber")
	for _, p := range prior {
		s.addSolve(u.ID, puzzle.Cube3, p.secs, p.penalty)
	}
	if len(prior) > 0 {
		s.stats[statKey{u.ID, puzzle.Cube3}] = solve.BestsFrom(s.history(u.ID, puzzle.Cube3))
	}
	return s, u.ID
}

func TestRecordSolveNewBests(t *testing.T) {
	ten := func(n int) []timed { return slices.Repeat([]timed{done(10)}, n) }
	tests := []struct {
		name      string
		prior     []timed // oldest first
		solve     timed
		want      NewBests
		ao5, ao12 string // the current averages; "" for none
	}{
		{"the first solve", nil, done(12.34), NewBests{Single: true}, "", ""},
		// Best Ao5 before: 11, 12, 13 → 12. Now 9, 14, 13, 12, 11 → 12.
		{"a faster single", []timed{done(10), done(11), done(12), done(13), done(14)}, done(9),
			NewBests{Single: true}, "12s", ""},
		{"a slower solve", []timed{done(10), done(11), done(12), done(13), done(14)}, done(15),
			NewBests{}, "13s", ""},
		// The same Ao5 as the best is not a new best.
		{"an equal single", []timed{done(10), done(11), done(12), done(13), done(14)}, done(10),
			NewBests{}, "12s", ""},
		// Best Ao5 before: 11, 12, 13 → 12. Now 10.5, 13, 12, 11, 10 → 10.5, 11, 12 → 11.17.
		{"a new Ao5 without a new single", []timed{done(20), done(10), done(11), done(12), done(13)}, done(10.5),
			NewBests{Ao5: true}, "11.17s", ""},
		{"the fifth solve sets the first Ao5", []timed{done(10), done(11), done(12), done(13)}, done(14),
			NewBests{Ao5: true}, "12s", ""},
		{"the twelfth sets the first Ao12", ten(11), done(9),
			NewBests{Single: true, Ao12: true}, "10s", "10s"},
		{"a +2 counts with its 2 seconds", []timed{done(11)}, plus2(9.5), NewBests{}, "", ""},
		{"a +2 can be a new single", []timed{done(11)}, plus2(8.5), NewBests{Single: true}, "", ""},
		// The DNF is the worst and is dropped: 14, 13, 12 → 13.
		{"a DNF sets no single", []timed{done(10), done(11), done(12), done(13), done(14)}, dnf(5),
			NewBests{}, "13s", ""},
		{"a DNF average sets no Ao5", []timed{done(10), dnf(11), done(12), done(13)}, dnf(5),
			NewBests{}, "DNF", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s, userID := storeWithHistory(tt.prior...)
			tx := &fakeTx{store: s}
			a := tt.solve.attempt(t)

			got, err := NewRecordSolve(tx).Execute(t.Context(), RecordSolveInput{DiscordID: 500, Username: "cuber", Puzzle: puzzle.Cube3, Attempt: a})
			if err != nil {
				t.Fatal(err)
			}
			if got.New != tt.want {
				t.Errorf("new bests = %+v, want %+v", got.New, tt.want)
			}
			if showMean(got.Ao5) != tt.ao5 || showMean(got.Ao12) != tt.ao12 {
				t.Errorf("current Ao5, Ao12 = %s, %s; want %s, %s", showMean(got.Ao5), showMean(got.Ao12), tt.ao5, tt.ao12)
			}
			stored, ok := s.solves[got.TimeID]
			if !ok || stored.userID != userID || stored.puzzle != puzzle.Cube3 || stored.attempt.Raw != a.Raw || stored.attempt.Penalty != a.Penalty {
				t.Errorf("stored solve %d = %+v, want the attempt as stopped: raw time and penalty apart", got.TimeID, stored)
			}
			history := s.history(userID, puzzle.Cube3)
			if history[0].ID != got.TimeID {
				t.Errorf("the newest solve is %d, want the one just saved, %d", history[0].ID, got.TimeID)
			}
			// The stored bests are recomputed from the whole history.
			want, bests := solve.BestsFrom(history), s.stats[statKey{userID, puzzle.Cube3}]
			if show(bests.Single) != show(want.Single) || show(bests.Ao5) != show(want.Ao5) || show(bests.Ao12) != show(want.Ao12) {
				t.Errorf("stored bests = %s %s %s, want %s %s %s", show(bests.Single), show(bests.Ao5), show(bests.Ao12), show(want.Single), show(want.Ao5), show(want.Ao12))
			}
			if len(s.daily) != 0 {
				t.Errorf("daily entries = %v, want none for a solve that isn't a daily one", s.daily)
			}
			if tx.count != 1 || s.calls[0] != "EnsureUser" {
				t.Errorf("%d transactions, calls %v; want 1, EnsureUser first", tx.count, s.calls)
			}
		})
	}
}

func TestRecordSolveNewLevel(t *testing.T) {
	times := func(n int, s float64) []timed { return slices.Repeat([]timed{done(s)}, n) }
	tests := []struct {
		name    string
		puzzle  puzzle.Puzzle
		prior   []timed // oldest first
		solve   timed
		newAo12 bool
		want    level.Level
	}{
		{"no Ao12 yet", puzzle.Cube3, times(5, 10), done(10), false, 0},
		{"the first Ao12", puzzle.Cube3, times(11, 13), done(13), true, 15},
		{"a first Ao12 on a barrier isn't under it", puzzle.Cube3, times(11, 20), done(20), true, 25},
		{"a first Ao12 over a minute", puzzle.Cube3, times(11, 70), done(70), true, 0},
		// Best Ao12 before: 20.11. Now one 22 and eleven 19.9 → 19.90.
		{"the next level", puzzle.Cube3, append(times(2, 22), times(10, 19.9)...), done(19.9), true, 20},
		// Best Ao12 before: 20.32. Now two 22 and ten 19.9 → 20.11.
		{"a new Ao12 in the same level", puzzle.Cube3, append(times(3, 22), times(9, 19.9)...), done(19.9), true, 0},
		{"no new Ao12", puzzle.Cube3, times(12, 10), done(15), false, 0},
		{"a puzzle without levels", puzzle.Cube3OH, times(11, 13), done(13), true, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := newFakeStore()
			u := s.addUser(500, "cuber")
			for _, p := range tt.prior {
				s.addSolve(u.ID, tt.puzzle, p.secs, p.penalty)
			}
			s.stats[statKey{u.ID, tt.puzzle}] = solve.BestsFrom(s.history(u.ID, tt.puzzle))

			got, err := NewRecordSolve(&fakeTx{store: s}).Execute(t.Context(), RecordSolveInput{DiscordID: 500, Username: "cuber", Puzzle: tt.puzzle, Attempt: tt.solve.attempt(t)})
			if err != nil {
				t.Fatal(err)
			}
			if got.New.Ao12 != tt.newAo12 || got.NewLevel != tt.want {
				t.Errorf("new Ao12 %v, new level %d; want %v, %d", got.New.Ao12, got.NewLevel, tt.newAo12, tt.want)
			}
		})
	}
}

// A user's first solve creates their row.
func TestRecordSolveNewUser(t *testing.T) {
	s := newFakeStore()
	tx := &fakeTx{store: s}
	got, err := NewRecordSolve(tx).Execute(t.Context(), RecordSolveInput{DiscordID: 777, Username: "newcomer", Puzzle: puzzle.Cube4, Attempt: done(61.5).attempt(t)})
	if err != nil {
		t.Fatal(err)
	}
	u, ok := s.users[777]
	if !ok || u.Name != "newcomer" {
		t.Fatalf("users = %v, want newcomer created", s.users)
	}
	if r := s.solves[got.TimeID]; r.userID != u.ID || r.puzzle != puzzle.Cube4 {
		t.Errorf("solve stored as %+v, want the new user's 4x4", r)
	}
	if b := s.stats[statKey{u.ID, puzzle.Cube4}]; show(b.Single) != "1m1.5s" {
		t.Errorf("best single = %s, want 1m1.5s", show(b.Single))
	}
}

var today = civil.Date{Year: 2026, Month: 12, Day: 13}

// A daily solve is entered for the date the timer carries.
func TestRecordSolveDaily(t *testing.T) {
	s, userID := storeWithHistory(done(10))
	tx := &fakeTx{store: s}
	a := plus2(12.34).attempt(t)

	got, err := NewRecordSolve(tx).Execute(t.Context(), RecordSolveInput{DiscordID: 500, Username: "cuber", Puzzle: challenge.Puzzle, Attempt: a, DailyDate: today})
	if err != nil {
		t.Fatal(err)
	}
	if e, ok := s.daily[dailyKey{userID, today}]; !ok || e.Raw != a.Raw || e.Penalty != a.Penalty {
		t.Errorf("daily entry = %+v %v, want the attempt for %s", e, ok, today)
	}
	if _, ok := s.solves[got.TimeID]; !ok {
		t.Error("the solve wasn't saved with the daily entry")
	}
	if tx.count != 1 {
		t.Errorf("%d transactions, want 1", tx.count)
	}
}

// A second daily entry for the same day is refused, and the whole transaction
// rolls back: the solve and the bests stay as they were.
func TestRecordSolveDailyAlreadyEntered(t *testing.T) {
	t.Run("an existing user", func(t *testing.T) {
		s, userID := storeWithHistory(done(10), done(11))
		s.daily[dailyKey{userID, today}] = done(13).attempt(t)
		solves, stats := len(s.solves), s.stats[statKey{userID, puzzle.Cube3}]
		tx := &fakeTx{store: s}

		_, err := NewRecordSolve(tx).Execute(t.Context(), RecordSolveInput{DiscordID: 500, Username: "cuber", Puzzle: challenge.Puzzle, Attempt: done(8).attempt(t), DailyDate: today})
		if !errors.Is(err, challenge.ErrAlreadyEntered) {
			t.Fatalf("err = %v, want ErrAlreadyEntered", err)
		}
		if len(s.solves) != solves || show(s.stats[statKey{userID, puzzle.Cube3}].Single) != show(stats.Single) {
			t.Errorf("%d solves, best single %s; want %d and %s, untouched", len(s.solves), show(s.stats[statKey{userID, puzzle.Cube3}].Single), solves, show(stats.Single))
		}
		if e := s.daily[dailyKey{userID, today}]; e.Raw != secs(13) {
			t.Errorf("daily entry = %v, want the first one kept", e.Raw)
		}
	})
	// An entry for another day doesn't block today's.
	t.Run("another date", func(t *testing.T) {
		s, userID := storeWithHistory()
		s.daily[dailyKey{userID, civil.Date{Year: 2026, Month: 12, Day: 12}}] = done(13).attempt(t)
		tx := &fakeTx{store: s}
		if _, err := NewRecordSolve(tx).Execute(t.Context(), RecordSolveInput{DiscordID: 500, Username: "cuber", Puzzle: challenge.Puzzle, Attempt: done(8).attempt(t), DailyDate: today}); err != nil {
			t.Fatalf("err = %v, want yesterday's entry not to block today's", err)
		}
	})
}
