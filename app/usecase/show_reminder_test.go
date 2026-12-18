package usecase

import (
	"slices"
	"testing"

	"cubecrafter/app/domain/reminder"
)

func TestShowReminder(t *testing.T) {
	london := schedule(t, "09:00", "Europe/London")
	withReminder := func(active bool) func(s *fakeStore) {
		return func(s *fakeStore) {
			u := s.addUser(500, "cuber")
			s.reminders[u.ID] = reminder.Reminder{ID: 7, UserID: u.ID, Schedule: london, Active: active}
		}
	}
	tests := []struct {
		name       string
		setup      func(s *fakeStore)
		wantOK     bool
		wantActive bool
		wantCalls  []string
	}{
		{"no user", func(*fakeStore) {}, false, false, []string{"GetUser"}},
		{"no reminder", func(s *fakeStore) { s.addUser(500, "cuber") }, false, false, []string{"GetUser", "GetDailyReminder"}},
		{"on", withReminder(true), true, true, []string{"GetUser", "GetDailyReminder"}},
		{"off", withReminder(false), true, false, []string{"GetUser", "GetDailyReminder"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := newFakeStore()
			tt.setup(s)

			r, ok, err := NewShowReminder(s, s).Execute(t.Context(), 500)
			if err != nil {
				t.Fatal(err)
			}
			if ok != tt.wantOK {
				t.Fatalf("ok = %v, want %v", ok, tt.wantOK)
			}
			if ok && (!r.Schedule.Equal(london) || r.Active != tt.wantActive) {
				t.Errorf("reminder = %s %s, active %v; want 09:00 Europe/London, active %v", r.Schedule.Time(), r.Schedule.Timezone(), r.Active, tt.wantActive)
			}
			// Only reads: no user row is created for someone who has none.
			if !slices.Equal(s.calls, tt.wantCalls) {
				t.Errorf("calls = %v, want %v", s.calls, tt.wantCalls)
			}
		})
	}
}
