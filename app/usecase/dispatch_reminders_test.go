package usecase

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"

	"cubecrafter/app/domain/civil"
	"cubecrafter/app/domain/reminder"
	"cubecrafter/app/domain/solve"
	"cubecrafter/app/domain/user"
)

func losAngeles(t *testing.T) *time.Location {
	t.Helper()
	loc, err := time.LoadLocation("America/Los_Angeles")
	if err != nil {
		t.Fatal(err)
	}
	return loc
}

// addReminder stores a user with an active reminder at hhmm in tz.
func addReminder(t *testing.T, s *fakeStore, discordID, reminderID int64, hhmm, tz string) user.User {
	t.Helper()
	u := s.addUser(discordID, "cuber")
	s.reminders[u.ID] = reminder.Reminder{ID: reminderID, UserID: u.ID, Schedule: schedule(t, hhmm, tz), Active: true}
	return u
}

// An evening reminder west of UTC fires once per local day, although its time
// is past midnight UTC. The clock is moved, not waited for.
func TestDispatchRemindersOncePerLocalDay(t *testing.T) {
	la := losAngeles(t)
	s := newFakeStore()
	u := addReminder(t, s, 500, 7, "20:00", "America/Los_Angeles")
	notifier := &fakeNotifier{}
	var now time.Time
	uc := NewDispatchReminders(s, s, notifier, ClockFunc(func() time.Time { return now }))

	steps := []struct {
		at       time.Time
		wantSent int
		wantLast civil.Date // the local date stored as sent
	}{
		{time.Date(2026, 12, 13, 19, 59, 0, 0, la), 0, civil.Date{}},
		{time.Date(2026, 12, 13, 20, 0, 0, 0, la), 1, civil.Date{Year: 2026, Month: 12, Day: 13}}, // 04:00 Dec 14 UTC
		{time.Date(2026, 12, 13, 20, 1, 0, 0, la), 0, civil.Date{Year: 2026, Month: 12, Day: 13}},
		{time.Date(2026, 12, 13, 23, 59, 0, 0, la), 0, civil.Date{Year: 2026, Month: 12, Day: 13}},
		{time.Date(2026, 12, 14, 0, 0, 0, 0, la), 0, civil.Date{Year: 2026, Month: 12, Day: 13}},
		{time.Date(2026, 12, 14, 20, 0, 0, 0, la), 1, civil.Date{Year: 2026, Month: 12, Day: 14}},
	}
	for _, st := range steps {
		now = st.at
		before := len(notifier.sent)
		res, err := uc.Execute(t.Context())
		if err != nil {
			t.Fatalf("at %v: %v", st.at, err)
		}
		if sent := len(notifier.sent) - before; sent != st.wantSent || res.Sent != st.wantSent || res.Due != st.wantSent {
			t.Fatalf("at %v: %d sent (result %+v), want %d", st.at, sent, res, st.wantSent)
		}
		if got := s.reminders[u.ID].LastSent; got != st.wantLast {
			t.Fatalf("at %v: last sent %v, want %v", st.at, got, st.wantLast)
		}
	}
	if !slices.Equal(notifier.sent, []int64{500, 500}) {
		t.Fatalf("reminded %v, want 500 twice", notifier.sent)
	}
}

// Whether the user has played is checked on the UTC challenge date, the one
// the reminder asks them to play (Build Plan 14.11), not their local date.
func TestDispatchRemindersAlreadyPlayed(t *testing.T) {
	la := losAngeles(t)
	eveningLA := time.Date(2026, 12, 13, 20, 0, 0, 0, la) // Dec 14 UTC
	localDay := civil.Date{Year: 2026, Month: 12, Day: 13}
	tests := []struct {
		name      string
		entryOn   civil.Date
		wantSent  int
		wantPlays int
	}{
		{"entered today's UTC challenge: not sent", dailyToday, 0, 1},
		{"entered only the local date's challenge: sent", dailyYesterday, 1, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := newFakeStore()
			u := addReminder(t, s, 500, 7, "20:00", "America/Los_Angeles")
			s.daily[dailyKey{u.ID, tt.entryOn}] = solve.Attempt{Raw: secs(10)}
			notifier := &fakeNotifier{}

			res, err := NewDispatchReminders(s, s, notifier, fixedClock(eveningLA)).Execute(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			if res.Sent != tt.wantSent || res.AlreadyPlayed != tt.wantPlays || len(notifier.sent) != tt.wantSent {
				t.Fatalf("result %+v, reminded %v; want %d sent, %d already played", res, notifier.sent, tt.wantSent, tt.wantPlays)
			}
			// Marked either way, for the local date.
			if got := s.reminders[u.ID].LastSent; got != localDay {
				t.Fatalf("last sent %v, want %v", got, localDay)
			}
		})
	}
}

// A failed mark sends nothing, and leaves the reminder for the next check.
func TestDispatchRemindersMarkFails(t *testing.T) {
	s := newFakeStore()
	u := addReminder(t, s, 500, 7, "09:00", "UTC")
	s.markErr = errors.New("database down")
	notifier := &fakeNotifier{}

	res, err := NewDispatchReminders(s, s, notifier, fixedClock(time.Date(2026, 12, 14, 9, 0, 0, 0, time.UTC))).Execute(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if len(notifier.sent) != 0 || res.Sent != 0 {
		t.Fatalf("reminded %v, want nobody", notifier.sent)
	}
	if len(res.Failed) != 1 || !errors.Is(res.Failed[0], s.markErr) {
		t.Fatalf("Failed = %v, want the mark's error", res.Failed)
	}
	if got := s.reminders[u.ID].LastSent; got != (civil.Date{}) {
		t.Fatalf("last sent %v, want never", got)
	}
}

// A user who can't be messaged is counted apart from a failure. Either way
// the reminder is marked, and waits for tomorrow.
func TestDispatchRemindersUnreachable(t *testing.T) {
	nine := time.Date(2026, 12, 14, 9, 0, 0, 0, time.UTC)
	tests := []struct {
		name            string
		err             error
		wantUnreachable int
		wantFailed      int
	}{
		{"DMs closed", fmt.Errorf("discord: 403: %w", ErrRecipientUnreachable), 1, 0},
		{"any other failure", errors.New("discord: 500"), 0, 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := newFakeStore()
			u := addReminder(t, s, 500, 7, "09:00", "UTC")
			notifier := &fakeNotifier{errs: map[int64]error{500: tt.err}}

			res, err := NewDispatchReminders(s, s, notifier, fixedClock(nine)).Execute(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			if res.Unreachable != tt.wantUnreachable || len(res.Failed) != tt.wantFailed || res.Sent != 0 {
				t.Fatalf("result %+v, want %d unreachable, %d failed", res, tt.wantUnreachable, tt.wantFailed)
			}
			if got, want := s.reminders[u.ID].LastSent, (civil.Date{Year: 2026, Month: 12, Day: 14}); got != want {
				t.Fatalf("last sent %v, want %v", got, want)
			}
		})
	}
}

func TestDispatchRemindersPassesBadIDs(t *testing.T) {
	s := newFakeStore()
	s.badReminders = []int64{3, 9}

	res, err := NewDispatchReminders(s, s, &fakeNotifier{}, fixedClock(eveningInPacific)).Execute(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(res.BadIDs, []int64{3, 9}) {
		t.Fatalf("BadIDs = %v, want [3 9]", res.BadIDs)
	}
}

// Shutdown stops the check before the next reminder, but never cuts short a
// message already started.
func TestDispatchRemindersStopsOnCancel(t *testing.T) {
	s := newFakeStore()
	addReminder(t, s, 500, 7, "09:00", "UTC")
	second := addReminder(t, s, 600, 8, "09:00", "UTC")
	ctx, cancel := context.WithCancel(t.Context())
	var sendCtxErr error
	var hasDeadline bool
	notifier := &fakeNotifier{onSend: func(sendCtx context.Context) {
		cancel() // shutdown arrives while the first message is on its way
		sendCtxErr = sendCtx.Err()
		_, hasDeadline = sendCtx.Deadline()
	}}

	res, err := NewDispatchReminders(s, s, notifier, fixedClock(time.Date(2026, 12, 14, 9, 0, 0, 0, time.UTC))).Execute(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(notifier.sent, []int64{500}) || res.Sent != 1 {
		t.Fatalf("reminded %v (result %+v), want only 500", notifier.sent, res)
	}
	if sendCtxErr != nil || !hasDeadline {
		t.Fatalf("message context: err %v, deadline %v; want not cut short, with its own limit", sendCtxErr, hasDeadline)
	}
	if got := s.reminders[second.ID].LastSent; got != (civil.Date{}) {
		t.Fatalf("second reminder last sent %v, want untouched for the next check", got)
	}
}
