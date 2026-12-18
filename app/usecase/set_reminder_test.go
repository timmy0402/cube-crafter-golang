package usecase

import (
	"errors"
	"slices"
	"testing"

	"cubecrafter/app/domain/reminder"
)

// A new user's reminder is stored turned on, in one transaction that creates
// their user row first, and the schedule comes back trimmed.
func TestSetReminder(t *testing.T) {
	s := newFakeStore()
	tx := &fakeTx{store: s}

	got, err := NewSetReminder(tx).Execute(t.Context(), SetReminderInput{
		DiscordID: 500, Username: "cuber", Time: " 09:00 ", Timezone: " Europe/London ",
	})
	if err != nil {
		t.Fatal(err)
	}
	if got.Time() != "09:00" || got.Timezone() != "Europe/London" {
		t.Errorf("schedule = %s %s, want 09:00 Europe/London", got.Time(), got.Timezone())
	}
	if tx.count != 1 {
		t.Errorf("%d transactions, want 1", tx.count)
	}
	if want := []string{"EnsureUser", "UpsertDailyReminder"}; !slices.Equal(s.calls, want) {
		t.Errorf("calls = %v, want %v", s.calls, want)
	}
	u, ok := s.users[500]
	if !ok {
		t.Fatal("no user row for 500")
	}
	if r := s.reminders[u.ID]; !r.Active || !r.Schedule.Equal(got) {
		t.Errorf("stored reminder = %s %s, active %v; want %s %s, active", r.Schedule.Time(), r.Schedule.Timezone(), r.Active, got.Time(), got.Timezone())
	}
}

// A time or zone that doesn't parse is refused before the transaction, so
// nothing is read or written, not even a user row.
func TestSetReminderRefused(t *testing.T) {
	tests := []struct {
		name, time, zone string
		want             error
	}{
		{"bad time", "9:00", "Europe/London", reminder.ErrInvalidTime},
		{"bad zone", "09:00", "Mars/Olympus", reminder.ErrInvalidTimezone},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := newFakeStore()
			tx := &fakeTx{store: s}

			_, err := NewSetReminder(tx).Execute(t.Context(), SetReminderInput{
				DiscordID: 500, Username: "cuber", Time: tt.time, Timezone: tt.zone,
			})
			if !errors.Is(err, tt.want) {
				t.Fatalf("err = %v, want %v", err, tt.want)
			}
			if tx.count != 0 || len(s.calls) != 0 {
				t.Errorf("%d transactions and calls %v, want none", tx.count, s.calls)
			}
			if len(s.users) != 0 || len(s.reminders) != 0 {
				t.Errorf("%d users and %d reminders, want nothing written", len(s.users), len(s.reminders))
			}
		})
	}
}

// When the reminder can't be stored, the user row created for it is rolled
// back too.
func TestSetReminderSaveFails(t *testing.T) {
	s := newFakeStore()
	broken := errors.New("postgres: upsert daily reminder: connection reset")
	s.reminderErr = broken

	_, err := NewSetReminder(&fakeTx{store: s}).Execute(t.Context(), SetReminderInput{
		DiscordID: 500, Username: "cuber", Time: "09:00", Timezone: "Europe/London",
	})
	if !errors.Is(err, broken) {
		t.Fatalf("err = %v, want %v", err, broken)
	}
	if _, ok := s.users[500]; ok {
		t.Error("user 500 was kept, want it rolled back")
	}
}
