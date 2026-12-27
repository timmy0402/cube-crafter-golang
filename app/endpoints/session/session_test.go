package session

import (
	"errors"
	"regexp"
	"testing"
	"testing/synctest"
	"time"

	"cubecrafter/app/domain/civil"
	"cubecrafter/app/domain/puzzle"
	"cubecrafter/app/domain/solve"
)

const owner = 500

// click is a click by the owner with a token named after it.
func click(token string) Click {
	return Click{UserID: owner, AppID: 200, Token: token}
}

// newTimer adds a 3x3 timer owned by owner, shown by a command with the token
// "cmd".
func newTimer(s *Store) Timer {
	return s.New(Timer{OwnerID: owner, Username: "cuber", Puzzle: puzzle.Cube3, AppID: 200, Token: "cmd"})
}

// reviewTimer adds a timer and stops it after raw.
func reviewTimer(t *testing.T, s *Store, raw time.Duration) Timer {
	t.Helper()
	tm := newTimer(s)
	mustClick(t)(s.Start(tm.ID, click("start")))
	time.Sleep(raw)
	return mustClick(t)(s.Stop(tm.ID, click("stop")))
}

// mustClick fails the test if a click fails, and returns the timer.
func mustClick(t *testing.T) func(Timer, error) Timer {
	return func(tm Timer, err error) Timer {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return tm
	}
}

func TestNew(t *testing.T) {
	s := NewStore(IdleTimeout, nil)
	a := s.New(Timer{ID: "chosen", OwnerID: owner, Username: "cuber", Puzzle: puzzle.Cube4, State: Review, Token: "cmd"})
	b := newTimer(s)

	if !regexp.MustCompile(`^[0-9a-f]{16}$`).MatchString(a.ID) || a.ID == b.ID {
		t.Errorf("IDs %q and %q, want two different 16-hex-character IDs", a.ID, b.ID)
	}
	if a.State != Ready || a.Puzzle != puzzle.Cube4 || a.OwnerID != owner || a.Token != "cmd" {
		t.Errorf("timer = %+v, want Ready with the command's owner, puzzle and token", a)
	}
	if got, ok := s.Get(a.ID); !ok || got != a {
		t.Errorf("Get = %+v %v, want the timer New returned", got, ok)
	}
}

// Len counts the timers stored, whatever their state, and drops one that is
// removed.
func TestStoreLen(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := NewStore(IdleTimeout, nil)
		if n := s.Len(); n != 0 {
			t.Fatalf("Len of a new store = %d, want 0", n)
		}
		reviewTimer(t, s, time.Second)
		ready := newTimer(s)
		if n := s.Len(); n != 2 {
			t.Fatalf("Len = %d, want 2", n)
		}
		mustClick(t)(s.Cancel(ready.ID, click("cancel")))
		if n := s.Len(); n != 1 {
			t.Fatalf("Len after a Cancel = %d, want 1", n)
		}
	})
}

// A whole run: Start, Stop, +2, +2 again, DNF, then Confirm, as the done-when
// of phase 5 lists it.
func TestTimerPath(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := NewStore(IdleTimeout, nil)
		tm := newTimer(s)

		tm = mustClick(t)(s.Start(tm.ID, click("start")))
		if tm.State != Running || tm.Token != "start" {
			t.Fatalf("after Start: %v with token %q, want Running and the click's token", tm.State, tm.Token)
		}
		time.Sleep(12345678 * time.Microsecond)
		tm = mustClick(t)(s.Stop(tm.ID, click("stop")))
		// 12.345678 s, truncated to the centisecond.
		if tm.State != Review || tm.Attempt.Raw != 12340*time.Millisecond || tm.Attempt.Penalty != solve.PenaltyNone {
			t.Fatalf("after Stop: %v %v %v, want Review 12.34s with no penalty", tm.State, tm.Attempt.Raw, tm.Attempt.Penalty)
		}

		steps := []struct {
			name   string
			do     func(string, Click) (Timer, error)
			want   solve.Penalty
			reason string
		}{
			{"+2", s.TogglePlus2, solve.PenaltyPlus2, ""},
			{"+2 again", s.TogglePlus2, solve.PenaltyNone, "a second +2 takes it away"},
			{"DNF", s.ToggleDNF, solve.PenaltyDNF, ""},
			{"+2 on the DNF", s.TogglePlus2, solve.PenaltyPlus2, "switches to a +2"},
			{"DNF on the +2", s.ToggleDNF, solve.PenaltyDNF, "switches to a DNF"},
			{"DNF again", s.ToggleDNF, solve.PenaltyNone, "a second DNF takes it away"},
			{"DNF", s.ToggleDNF, solve.PenaltyDNF, ""},
		}
		for _, st := range steps {
			tm = mustClick(t)(st.do(tm.ID, click(st.name)))
			if tm.Attempt.Penalty != st.want || tm.Attempt.Raw != 12340*time.Millisecond || tm.Token != st.name {
				t.Fatalf("%s: %v %v token %q, want %v 12.34s (%s)", st.name, tm.Attempt.Penalty, tm.Attempt.Raw, tm.Token, st.want, st.reason)
			}
		}

		tm = mustClick(t)(s.BeginSave(tm.ID, click("confirm")))
		if tm.State != Saving || tm.Attempt.Penalty != solve.PenaltyDNF {
			t.Fatalf("after Confirm: %v %v, want Saving the DNF", tm.State, tm.Attempt.Penalty)
		}
		s.EndSave(tm.ID, true)
		if _, ok := s.Get(tm.ID); ok {
			t.Error("the timer is still stored after its attempt was saved")
		}
	})
}

// Each click is refused in the states whose buttons don't offer it, and the
// timer stays as it was.
func TestClickRefused(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := NewStore(IdleTimeout, nil)
		ready := newTimer(s)
		running := newTimer(s)
		mustClick(t)(s.Start(running.ID, click("start")))
		review := reviewTimer(t, s, time.Second)
		saving := reviewTimer(t, s, time.Second)
		mustClick(t)(s.BeginSave(saving.ID, click("confirm")))
		daily := s.New(Timer{OwnerID: owner, Puzzle: puzzle.Cube3, DailyDate: civil.Date{Year: 2026, Month: 12, Day: 13}})
		mustClick(t)(s.Start(daily.ID, click("start")))
		mustClick(t)(s.Stop(daily.ID, click("stop")))

		tests := []struct {
			name string
			id   string
			do   func(string, Click) (Timer, error)
			want error
		}{
			{"Stop before Start", ready.ID, s.Stop, ErrNotStarted},
			{"+2 before Stop", ready.ID, s.TogglePlus2, ErrStale},
			{"Confirm before Stop", ready.ID, s.BeginSave, ErrStale},
			{"Delete before Stop", ready.ID, s.Delete, ErrStale},
			{"a second Start", running.ID, s.Start, ErrStale},
			{"DNF while running", running.ID, s.ToggleDNF, ErrStale},
			{"Start in review", review.ID, s.Start, ErrStale},
			{"a second Stop", review.ID, s.Stop, ErrStale},
			{"Cancel in review", review.ID, s.Cancel, ErrStale},
			{"a second Confirm", saving.ID, s.BeginSave, ErrStale},
			{"+2 while saving", saving.ID, s.TogglePlus2, ErrStale},
			{"Delete while saving", saving.ID, s.Delete, ErrStale},
			{"Delete on a daily timer", daily.ID, s.Delete, ErrStale},
			{"a timer that doesn't exist", "0123456789abcdef", s.Start, ErrGone},
		}
		for _, tt := range tests {
			before, _ := s.Get(tt.id)
			_, err := tt.do(tt.id, click("refused"))
			if !errors.Is(err, tt.want) {
				t.Errorf("%s: err = %v, want %v", tt.name, err, tt.want)
			}
			if after, _ := s.Get(tt.id); after != before {
				t.Errorf("%s: the timer changed to %+v", tt.name, after)
			}
		}
	})
}

func TestClickByAnotherUser(t *testing.T) {
	s := NewStore(IdleTimeout, nil)
	tm := newTimer(s)
	if _, err := s.Start(tm.ID, Click{UserID: owner + 1, Token: "intruder"}); !errors.Is(err, ErrNotOwner) {
		t.Fatalf("err = %v, want ErrNotOwner", err)
	}
	if _, err := s.Cancel(tm.ID, Click{UserID: owner + 1}); !errors.Is(err, ErrNotOwner) {
		t.Fatalf("Cancel: err = %v, want ErrNotOwner", err)
	}
	if got, _ := s.Get(tm.ID); got != tm {
		t.Errorf("timer = %+v, want it unchanged", got)
	}
}

func TestDeleteAndCancel(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := NewStore(IdleTimeout, nil)
		review := reviewTimer(t, s, time.Second)
		if tm := mustClick(t)(s.Delete(review.ID, click("delete"))); tm.Token != "delete" {
			t.Errorf("Delete returned token %q, want the click's", tm.Token)
		}
		ready := newTimer(s)
		mustClick(t)(s.Cancel(ready.ID, click("cancel")))
		running := newTimer(s)
		mustClick(t)(s.Start(running.ID, click("start")))
		mustClick(t)(s.Cancel(running.ID, click("cancel")))

		for _, id := range []string{review.ID, ready.ID, running.ID} {
			if _, ok := s.Get(id); ok {
				t.Errorf("timer %s is still stored", id)
			}
			if _, err := s.Start(id, click("late")); !errors.Is(err, ErrGone) {
				t.Errorf("a click after: err = %v, want ErrGone", err)
			}
		}
	})
}

// A failed save goes back to Review, so Confirm can be pressed again.
func TestSaveFailed(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := NewStore(IdleTimeout, nil)
		tm := reviewTimer(t, s, time.Second)
		mustClick(t)(s.BeginSave(tm.ID, click("confirm")))
		s.EndSave(tm.ID, false)
		if got, _ := s.Get(tm.ID); got.State != Review {
			t.Fatalf("state = %v, want Review", got.State)
		}
		mustClick(t)(s.BeginSave(tm.ID, click("confirm again")))
		s.EndSave(tm.ID, true)
		if _, ok := s.Get(tm.ID); ok {
			t.Error("the timer is still stored after the second Confirm saved")
		}
		s.EndSave(tm.ID, false) // a timer that is gone: nothing happens
	})
}

// expiries collects the timers a store times out.
func expiries() (chan Timer, func(Timer)) {
	ch := make(chan Timer, 10)
	return ch, func(t Timer) { ch <- t }
}

// expired returns the timers that have timed out so far.
func expired(ch chan Timer) []Timer {
	var out []Timer
	for {
		select {
		case t := <-ch:
			out = append(out, t)
		default:
			return out
		}
	}
}

func TestIdleTimeout(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ch, onExpire := expiries()
		s := NewStore(IdleTimeout, onExpire)
		tm := newTimer(s)

		time.Sleep(IdleTimeout - time.Second)
		synctest.Wait()
		if got := expired(ch); len(got) != 0 {
			t.Fatalf("timed out after %v: %+v", IdleTimeout-time.Second, got)
		}
		time.Sleep(time.Second)
		synctest.Wait()
		got := expired(ch)
		if len(got) != 1 || got[0].ID != tm.ID || got[0].Token != "cmd" || got[0].State != Ready {
			t.Fatalf("expired = %+v, want the Ready timer with the command's token", got)
		}
		if _, ok := s.Get(tm.ID); ok {
			t.Error("the timer is still stored after it timed out")
		}
		if _, err := s.Start(tm.ID, click("late")); !errors.Is(err, ErrGone) {
			t.Errorf("a click after the timeout: err = %v, want ErrGone", err)
		}
	})
}

// Each click that changes the timer starts the wait again, and the timeout
// carries the token of the latest one.
func TestIdleTimeoutRestartsOnClick(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ch, onExpire := expiries()
		s := NewStore(IdleTimeout, onExpire)
		tm := newTimer(s)

		time.Sleep(5 * time.Minute)
		mustClick(t)(s.Start(tm.ID, click("start")))
		time.Sleep(5 * time.Minute)
		mustClick(t)(s.Stop(tm.ID, click("stop")))
		time.Sleep(5 * time.Minute)
		mustClick(t)(s.TogglePlus2(tm.ID, click("plus2")))
		synctest.Wait()
		if got := expired(ch); len(got) != 0 {
			t.Fatalf("timed out 15 minutes in, though no wait passed 6: %+v", got)
		}

		time.Sleep(IdleTimeout)
		synctest.Wait()
		got := expired(ch)
		if len(got) != 1 || got[0].Token != "plus2" || got[0].State != Review || got[0].Attempt.Penalty != solve.PenaltyPlus2 {
			t.Fatalf("expired = %+v, want the reviewed +2 with the latest click's token", got)
		}
	})
}

// A running timer waits 14 minutes, so a long solve isn't thrown away. Stop
// puts it back on the 6 minutes of a timer that isn't running.
func TestRunningTimeout(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ch, onExpire := expiries()
		s := NewStore(IdleTimeout, onExpire)
		stopped, left := newTimer(s), newTimer(s)
		mustClick(t)(s.Start(stopped.ID, click("start")))
		mustClick(t)(s.Start(left.ID, click("start and leave")))

		time.Sleep(14*time.Minute - time.Second)
		synctest.Wait()
		if got := expired(ch); len(got) != 0 {
			t.Fatalf("timed out within 13:59 of Start: %+v", got)
		}
		tm := mustClick(t)(s.Stop(stopped.ID, click("stop")))
		if want := 14*time.Minute - time.Second; tm.State != Review || tm.Attempt.Raw != want {
			t.Fatalf("after Stop: %v %v, want Review with the full %v", tm.State, tm.Attempt.Raw, want)
		}

		time.Sleep(time.Second) // 14:00 after Start
		synctest.Wait()
		got := expired(ch)
		if len(got) != 1 || got[0].ID != left.ID || got[0].State != Running || got[0].Token != "start and leave" {
			t.Fatalf("expired = %+v, want only the timer left running, with its Start click's token", got)
		}

		time.Sleep(6*time.Minute - 2*time.Second) // 5:59 after Stop
		synctest.Wait()
		if got := expired(ch); len(got) != 0 {
			t.Fatalf("timed out within 5:59 of Stop: %+v", got)
		}
		time.Sleep(time.Second)
		synctest.Wait()
		got = expired(ch)
		if len(got) != 1 || got[0].ID != stopped.ID || got[0].State != Review || got[0].Token != "stop" {
			t.Fatalf("expired = %+v, want the stopped timer 6 minutes after Stop, with that click's token", got)
		}
	})
}

// A refused click doesn't start the wait again, and doesn't replace the
// token: its reply is a new message, so its token can't edit the timer.
func TestRefusedClickKeepsWaitAndToken(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ch, onExpire := expiries()
		s := NewStore(IdleTimeout, onExpire)
		tm := newTimer(s)

		time.Sleep(5 * time.Minute)
		if _, err := s.Stop(tm.ID, click("stop too soon")); !errors.Is(err, ErrNotStarted) {
			t.Fatalf("err = %v, want ErrNotStarted", err)
		}
		if _, err := s.Start(tm.ID, Click{UserID: owner + 1, Token: "intruder"}); !errors.Is(err, ErrNotOwner) {
			t.Fatalf("err = %v, want ErrNotOwner", err)
		}
		time.Sleep(time.Minute)
		synctest.Wait()
		got := expired(ch)
		if len(got) != 1 || got[0].Token != "cmd" {
			t.Fatalf("expired = %+v, want the timer with the command's token, 6 minutes after it was shown", got)
		}
	})
}

// A timer still saving when its wait ends waits again instead of timing out.
func TestIdleTimeoutWhileSaving(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ch, onExpire := expiries()
		s := NewStore(IdleTimeout, onExpire)
		tm := reviewTimer(t, s, time.Second)
		mustClick(t)(s.BeginSave(tm.ID, click("confirm")))

		time.Sleep(IdleTimeout + time.Second)
		synctest.Wait()
		if got := expired(ch); len(got) != 0 {
			t.Fatalf("timed out while saving: %+v", got)
		}
		s.EndSave(tm.ID, false)
		time.Sleep(IdleTimeout)
		synctest.Wait()
		if got := expired(ch); len(got) != 1 || got[0].State != Review {
			t.Fatalf("expired = %+v, want the timer back in Review", got)
		}
	})
}
