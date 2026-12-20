package usecase

import (
	"context"
	"errors"
	"fmt"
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

// nineUTC is 09:00 on 2026-12-14 UTC, whose challenge date is dailyToday.
var nineUTC = time.Date(2026, 12, 14, 9, 0, 0, 0, time.UTC)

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

// addChallenges stores a daily challenge for each date, so the reminders due
// then aren't held back.
func addChallenges(s *fakeStore, dates ...civil.Date) {
	for _, d := range dates {
		s.dailies[d] = challenge.Daily{Date: d, Puzzle: puzzle.Cube3, Scramble: "R U R' U'"}
	}
}

// An evening reminder west of UTC fires once per local day, although its time
// is past midnight UTC. The clock is moved, not waited for.
func TestDispatchRemindersOncePerLocalDay(t *testing.T) {
	la := losAngeles(t)
	s := newFakeStore()
	addChallenges(s, dailyToday, civil.Date{Year: 2026, Month: 12, Day: 15})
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
			addChallenges(s, dailyToday)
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

// A due reminder waits, unmarked, while today's challenge isn't written: the
// message asks the user to play it. Once it is written, the next check sends
// the reminder.
func TestDispatchRemindersWaitForTodaysChallenge(t *testing.T) {
	s := newFakeStore()
	u := addReminder(t, s, 500, 7, "00:00", "UTC")
	notifier := &fakeNotifier{}
	now := time.Date(2026, 12, 14, 0, 0, 0, 0, time.UTC)
	uc := NewDispatchReminders(s, s, notifier, ClockFunc(func() time.Time { return now }))

	res, err := uc.Execute(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if res.Due != 1 || res.Deferred != 1 || len(notifier.sent) != 0 {
		t.Fatalf("result %+v, reminded %v; want 1 due and deferred, nobody reminded", res, notifier.sent)
	}
	if got := s.reminders[u.ID].LastSent; !got.IsZero() {
		t.Fatalf("last sent %v, want unmarked for a later check", got)
	}

	addChallenges(s, dailyToday)
	now = now.Add(time.Minute)
	if res, err = uc.Execute(t.Context()); err != nil || res.Sent != 1 {
		t.Fatalf("once the challenge is written: result %+v, err %v; want 1 sent", res, err)
	}
	if !slices.Equal(notifier.sent, []int64{500}) {
		t.Fatalf("reminded %v, want 500 once", notifier.sent)
	}
}

// The mark comes after the message: when it fails, the message has gone out
// and the reminder stays unmarked, so the next check sends it again. That is
// the price of marking after sending.
func TestDispatchRemindersMarkFails(t *testing.T) {
	s := newFakeStore()
	addChallenges(s, dailyToday)
	u := addReminder(t, s, 500, 7, "09:00", "UTC")
	s.markErr = errors.New("database down")
	notifier := &fakeNotifier{}

	res, err := NewDispatchReminders(s, s, notifier, fixedClock(nineUTC)).Execute(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if res.Sent != 1 || !slices.Equal(notifier.sent, []int64{500}) {
		t.Fatalf("result %+v, reminded %v; want 500 sent before the mark", res, notifier.sent)
	}
	if len(res.Failed) != 1 || !errors.Is(res.Failed[0], s.markErr) {
		t.Fatalf("Failed = %v, want the mark's error", res.Failed)
	}
	if got := s.reminders[u.ID].LastSent; !got.IsZero() {
		t.Fatalf("last sent %v, want never: the mark failed", got)
	}
}

// A user who can't be messaged is counted apart from a failure. Either way
// the reminder is marked, and waits for tomorrow.
func TestDispatchRemindersUnreachable(t *testing.T) {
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
			addChallenges(s, dailyToday)
			u := addReminder(t, s, 500, 7, "09:00", "UTC")
			notifier := &fakeNotifier{errs: map[int64]error{500: tt.err}}

			res, err := NewDispatchReminders(s, s, notifier, fixedClock(nineUTC)).Execute(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			if res.Unreachable != tt.wantUnreachable || len(res.Failed) != tt.wantFailed || res.Sent != 0 || res.Halted != nil {
				t.Fatalf("result %+v, want %d unreachable, %d failed, not halted", res, tt.wantUnreachable, tt.wantFailed)
			}
			if got := s.reminders[u.ID].LastSent; got != dailyToday {
				t.Fatalf("last sent %v, want %v", got, dailyToday)
			}
		})
	}
}

// threeReminders stores reminders for 500, 600 and 700 at 09:00 UTC, in that
// order, each last sent on lastSent, and returns their users.
func threeReminders(t *testing.T, s *fakeStore, lastSent civil.Date) []user.User {
	t.Helper()
	var users []user.User
	for i, discordID := range []int64{500, 600, 700} {
		u := addReminder(t, s, discordID, int64(7+i), "09:00", "UTC")
		r := s.reminders[u.ID]
		r.LastSent = lastSent
		s.reminders[u.ID] = r
		users = append(users, u)
	}
	return users
}

// checkLastSent fails unless each user's reminder was last sent on the date
// at the same index.
func checkLastSent(t *testing.T, s *fakeStore, users []user.User, want ...civil.Date) {
	t.Helper()
	for i, u := range users {
		if got := s.reminders[u.ID].LastSent; got != want[i] {
			t.Fatalf("reminder of %d: last sent %v, want %v", u.DiscordID, got, want[i])
		}
	}
}

// When Discord rate limits a message, nothing was sent: that reminder isn't
// marked, keeping the date it had, and the check stops. It and the ones after
// it go out at the next check instead of being lost for the day.
func TestDispatchRemindersRateLimited(t *testing.T) {
	s := newFakeStore()
	addChallenges(s, dailyToday)
	users := threeReminders(t, s, dailyYesterday)
	notifier := &fakeNotifier{errs: map[int64]error{600: fmt.Errorf("discord: 429 Too Many Requests: %w", ErrRateLimited)}}
	now := nineUTC
	uc := NewDispatchReminders(s, s, notifier, ClockFunc(func() time.Time { return now }))

	res, err := uc.Execute(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if res.Due != 2 || res.Sent != 1 || res.Deferred != 1 || len(res.Failed) != 0 || !errors.Is(res.Halted, ErrRateLimited) {
		t.Fatalf("result %+v; want 2 due, 1 sent, 1 deferred, halted by the rate limit", res)
	}
	checkLastSent(t, s, users, dailyToday, dailyYesterday, dailyYesterday)

	notifier.errs = nil
	now = nineUTC.Add(time.Minute)
	if res, err = uc.Execute(t.Context()); err != nil || res.Sent != 2 {
		t.Fatalf("next check: result %+v, err %v; want the other 2 sent", res, err)
	}
	if !slices.Equal(notifier.sent, []int64{500, 600, 700}) {
		t.Fatalf("reminded %v, want 500, 600 and 700 once each", notifier.sent)
	}
}

// A message that runs out of time may have gone out, so its mark stays and it
// waits for tomorrow. The check stops, and the reminders after it go out at
// the next check.
func TestDispatchRemindersMessageTimesOut(t *testing.T) {
	s := newFakeStore()
	addChallenges(s, dailyToday)
	users := threeReminders(t, s, civil.Date{})
	notifier := &fakeNotifier{errs: map[int64]error{600: fmt.Errorf("discord: POST /channels/{channel}/messages: %w", context.DeadlineExceeded)}}
	now := nineUTC
	uc := NewDispatchReminders(s, s, notifier, ClockFunc(func() time.Time { return now }))

	res, err := uc.Execute(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if res.Sent != 1 || res.Deferred != 0 || len(res.Failed) != 1 || !errors.Is(res.Halted, context.DeadlineExceeded) {
		t.Fatalf("result %+v; want 1 sent, 1 failed, halted by the timeout", res)
	}
	checkLastSent(t, s, users, dailyToday, dailyToday, civil.Date{})

	notifier.errs = nil
	now = nineUTC.Add(time.Minute)
	if res, err = uc.Execute(t.Context()); err != nil || res.Sent != 1 {
		t.Fatalf("next check: result %+v, err %v; want 700 sent", res, err)
	}
	if !slices.Equal(notifier.sent, []int64{500, 700}) {
		t.Fatalf("reminded %v, want 500 and 700", notifier.sent)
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
	addChallenges(s, dailyToday)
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

	res, err := NewDispatchReminders(s, s, notifier, fixedClock(nineUTC)).Execute(ctx)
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

// Shutdown arriving while a reminder is being marked, after its message went
// out, doesn't cut the mark short, so the message isn't sent again after the
// restart. The next reminder waits for the next check.
func TestDispatchRemindersShutdownDuringMark(t *testing.T) {
	s := newFakeStore()
	addChallenges(s, dailyToday)
	first := addReminder(t, s, 500, 7, "09:00", "UTC")
	second := addReminder(t, s, 600, 8, "09:00", "UTC")
	ctx, cancel := context.WithCancel(t.Context())
	s.onMark = cancel // shutdown lands while the first reminder is being marked
	notifier := &fakeNotifier{}

	res, err := NewDispatchReminders(s, s, notifier, fixedClock(nineUTC)).Execute(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if res.Sent != 1 || len(res.Failed) != 0 || !slices.Equal(notifier.sent, []int64{500}) {
		t.Fatalf("result %+v, reminded %v; want 500 sent, nothing failed", res, notifier.sent)
	}
	if got := s.reminders[first.ID].LastSent; got != dailyToday {
		t.Fatalf("first reminder last sent %v, want %v", got, dailyToday)
	}
	if got := s.reminders[second.ID].LastSent; !got.IsZero() {
		t.Fatalf("second reminder last sent %v, want untouched for the next check", got)
	}
}
