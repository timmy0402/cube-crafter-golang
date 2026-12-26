// Package session keeps the timers of /stopwatch and /scramble in memory: whose
// each one is, where it is between Start and Confirm, and when it times out.
//
// A timer lives only in this process, so a restart loses every timer: a click
// on one afterwards finds nothing (ErrGone).
package session

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"sync"
	"time"

	"cubecrafter/app/domain/civil"
	"cubecrafter/app/domain/puzzle"
	"cubecrafter/app/domain/solve"
)

// IdleTimeout is how long a timer that isn't running waits for its owner's next
// click. Each click that changes the timer starts the wait again, so it
// measures idle time, not the timer's age.
const IdleTimeout = 360 * time.Second

// RunningTimeout is how long a running timer waits for Stop. Nobody clicks in
// the middle of a solve, so it is also the longest solve a timer can measure.
//
// It is close to the most possible: the edit that marks a timer as timed out
// uses the token of the Start click, which Discord accepts for 15 minutes, and
// that edit may take up to 30 s (component's timeoutEditLimit).
const RunningTimeout = 14 * time.Minute

// State is where a timer is between showing and saving.
type State uint8

const (
	Ready   State = iota // shown, not started: Start, Stop and Cancel
	Running              // started: Stop and Cancel
	Review               // stopped: Confirm, +2, DNF and Delete
	Saving               // Confirm is recording the solve
)

// Errors a click returns. A timer refuses a click with them and stays as it
// was.
var (
	// ErrGone: no timer has this ID. It was confirmed, deleted, cancelled or
	// timed out, or the bot restarted since it was shown.
	ErrGone = errors.New("session: no such timer")
	// ErrNotOwner: the click comes from someone other than the user whose
	// timer it is.
	ErrNotOwner = errors.New("session: the timer belongs to another user")
	// ErrNotStarted: Stop before Start.
	ErrNotStarted = errors.New("session: the timer hasn't started")
	// ErrStale: the timer's state doesn't take this click, such as a second
	// click on Confirm while the first is saving, or a click on a button the
	// timer's message no longer shows.
	ErrStale = errors.New("session: the timer can't take this click now")
)

// Timer is one timer. The store hands out copies, so a Timer can be read
// without a lock.
type Timer struct {
	ID       string // 16 hex characters, in every custom ID of its buttons
	OwnerID  int64  // the Discord user whose timer it is
	Username string
	Puzzle   puzzle.Puzzle
	// DailyDate is the date of the daily challenge whose scramble the timer
	// was shown with. Zero for a timer that isn't a daily one.
	DailyDate civil.Date

	State     State
	StartedAt time.Time     // set by Start
	Attempt   solve.Attempt // set by Stop, its penalty changed by +2 and DNF

	// AppID and Token answer the latest interaction whose original response
	// is the timer's message: the command that showed it, then each click
	// that changed it. The timeout edits the message with them. Every click
	// that changes the timer brings a fresh token, so the token is always
	// younger than its 15 minutes when the timer times out.
	AppID int64
	Token string
}

// IsDaily reports whether the timer is for the daily challenge.
func (t Timer) IsDaily() bool { return !t.DailyDate.IsZero() }

// Click is a click on one of a timer's buttons.
type Click struct {
	UserID int64 // who clicked
	AppID  int64
	Token  string // the click's interaction token
}

// Store holds the timers. Its methods are safe to call from several
// goroutines.
type Store struct {
	timeout  time.Duration // the wait in every state but Running
	onExpire func(Timer)

	mu     sync.Mutex
	timers map[string]*entry
}

// entry is a timer and its idle timer.
type entry struct {
	t    Timer
	gen  uint64 // counts the idle timer's restarts; an older one does nothing
	idle *time.Timer
}

// NewStore returns an empty store whose timers time out after timeout with no
// click, or after RunningTimeout while they are running. onExpire is called
// with each timer that times out, after it has left the store, on a goroutine
// of its own. It may be nil.
func NewStore(timeout time.Duration, onExpire func(Timer)) *Store {
	return &Store{timeout: timeout, onExpire: onExpire, timers: make(map[string]*entry)}
}

// New adds a timer in state Ready with a new ID, and starts waiting for its
// first click. t gives OwnerID, Username, Puzzle, DailyDate, AppID and Token:
// those of the command that shows the timer. New returns the timer as stored.
func (s *Store) New(t Timer) Timer {
	s.mu.Lock()
	defer s.mu.Unlock()
	t.ID = s.newID()
	t.State, t.StartedAt, t.Attempt = Ready, time.Time{}, solve.Attempt{}
	e := &entry{t: t}
	s.timers[t.ID] = e
	s.restart(e)
	return t
}

// Get returns the timer with this ID.
func (s *Store) Get(id string) (Timer, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	e, ok := s.timers[id]
	if !ok {
		return Timer{}, false
	}
	return e.t, true
}

// Len returns how many timers are stored, in any state.
func (s *Store) Len() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.timers)
}

// Start starts timing: Ready → Running.
func (s *Store) Start(id string, c Click) (Timer, error) {
	return s.click(id, c, false, func(t *Timer) error {
		if t.State != Ready {
			return ErrStale
		}
		t.State, t.StartedAt = Running, time.Now()
		return nil
	})
}

// Stop stops timing: Running → Review, with the time since Start as the
// attempt, truncated to the centisecond by solve.NewAttempt. Before Start it
// returns ErrNotStarted.
func (s *Store) Stop(id string, c Click) (Timer, error) {
	return s.click(id, c, false, func(t *Timer) error {
		switch t.State {
		case Ready:
			return ErrNotStarted
		case Running:
		default:
			return ErrStale
		}
		a, err := solve.NewAttempt(time.Since(t.StartedAt), solve.PenaltyNone)
		if err != nil {
			return err
		}
		t.State, t.Attempt = Review, a
		return nil
	})
}

// TogglePlus2 gives the stopped attempt a +2, or takes its +2 away. On a DNF
// it switches the attempt to a +2. Only in Review.
func (s *Store) TogglePlus2(id string, c Click) (Timer, error) {
	return s.click(id, c, false, func(t *Timer) error { return toggle(t, solve.PenaltyPlus2) })
}

// ToggleDNF marks the stopped attempt as a DNF, or takes the DNF away. On a +2
// it switches the attempt to a DNF. Only in Review.
func (s *Store) ToggleDNF(id string, c Click) (Timer, error) {
	return s.click(id, c, false, func(t *Timer) error { return toggle(t, solve.PenaltyDNF) })
}

// toggle sets the attempt's penalty to p, or to none if it is already p. The
// review buttons switch freely between the penalties: /adjust_time's +2
// guards don't apply to a solve not yet saved.
func toggle(t *Timer, p solve.Penalty) error {
	if t.State != Review {
		return ErrStale
	}
	if t.Attempt.Penalty == p {
		p = solve.PenaltyNone
	}
	a, err := solve.NewAttempt(t.Attempt.Raw, p)
	if err != nil {
		return err
	}
	t.Attempt = a
	return nil
}

// BeginSave starts saving the attempt: Review → Saving. Until EndSave, every
// click on the timer gets ErrStale, so a second Confirm can't save the
// attempt twice.
func (s *Store) BeginSave(id string, c Click) (Timer, error) {
	return s.click(id, c, false, func(t *Timer) error {
		if t.State != Review {
			return ErrStale
		}
		t.State = Saving
		return nil
	})
}

// EndSave ends what BeginSave started. Once the attempt is saved, the timer
// is removed. If saving failed, the timer goes back to Review, so the owner
// can press Confirm again.
func (s *Store) EndSave(id string, saved bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	e, ok := s.timers[id]
	if !ok || e.t.State != Saving {
		return
	}
	if saved {
		s.remove(e)
		return
	}
	e.t.State = Review
}

// Delete throws the stopped attempt away and removes the timer. Only in
// Review, and never on a daily timer: a daily attempt, once stopped, counts.
func (s *Store) Delete(id string, c Click) (Timer, error) {
	return s.click(id, c, true, func(t *Timer) error {
		if t.State != Review || t.IsDaily() {
			return ErrStale
		}
		return nil
	})
}

// Cancel removes the timer before it is stopped: from Ready or Running.
func (s *Store) Cancel(id string, c Click) (Timer, error) {
	return s.click(id, c, true, func(t *Timer) error {
		if t.State != Ready && t.State != Running {
			return ErrStale
		}
		return nil
	})
}

// click applies change to the timer with this ID, for a click by its owner.
// If change succeeds, the click's token answers the timer from then on and
// the idle wait starts again, or, with remove, the timer is removed. If it
// fails, the timer stays as it was, and its error is returned with the timer.
func (s *Store) click(id string, c Click, remove bool, change func(*Timer) error) (Timer, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	// get the timer associated with the click
	e, ok := s.timers[id]
	switch {
	case !ok:
		return Timer{}, ErrGone
	case c.UserID != e.t.OwnerID:
		return e.t, ErrNotOwner
	}
	t := e.t
	if err := change(&t); err != nil {
		return e.t, err
	}
	t.AppID, t.Token = c.AppID, c.Token
	e.t = t
	if remove {
		s.remove(e)
	} else {
		s.restart(e)
	}
	return t, nil
}

// restart starts the idle wait of e again, as long as its state allows:
// RunningTimeout while it is running, the store's timeout otherwise. s.mu must
// be held.
func (s *Store) restart(e *entry) {
	if e.idle != nil {
		e.idle.Stop()
	}
	e.gen++
	id, gen := e.t.ID, e.gen
	wait := s.timeout
	if e.t.State == Running {
		wait = RunningTimeout
	}
	e.idle = time.AfterFunc(wait, func() { s.expire(id, gen) })
}

// remove takes e out of the store. s.mu must be held.
func (s *Store) remove(e *entry) {
	if e.idle != nil {
		e.idle.Stop()
	}
	delete(s.timers, e.t.ID)
}

// expire times out the timer with this ID, unless a click has restarted its
// wait since the wait numbered gen began. A timer that is saving waits again:
// the save decides what happens to it.
func (s *Store) expire(id string, gen uint64) {
	s.mu.Lock()
	e, ok := s.timers[id]
	switch {
	case !ok || e.gen != gen:
		s.mu.Unlock()
		return
	case e.t.State == Saving:
		s.restart(e)
		s.mu.Unlock()
		return
	}
	s.remove(e)
	t := e.t
	s.mu.Unlock()
	if s.onExpire != nil {
		s.onExpire(t)
	}
}

// newID returns an ID no timer in the store has: 8 random bytes in hex.
// s.mu must be held.
func (s *Store) newID() string {
	for {
		var b [8]byte
		rand.Read(b[:]) // never fails
		id := hex.EncodeToString(b[:])
		if _, taken := s.timers[id]; !taken {
			return id
		}
	}
}
