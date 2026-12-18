package usecase

import (
	"slices"
	"testing"

	"cubecrafter/app/domain/reminder"
)

func TestDisableReminder(t *testing.T) {
	london := schedule(t, "09:00", "Europe/London")
	tests := []struct {
		name      string
		setup     func(s *fakeStore)
		wantFound bool
		wantCalls []string
	}{
		// No user row: nothing to turn off, and no row is created for it.
		{"no user", func(*fakeStore) {}, false, []string{"GetUser"}},
		{"no reminder", func(s *fakeStore) { s.addUser(500, "cuber") }, false, []string{"GetUser", "DisableDailyReminder"}},
		{"found", func(s *fakeStore) {
			u := s.addUser(500, "cuber")
			s.reminders[u.ID] = reminder.Reminder{ID: 7, UserID: u.ID, Schedule: london, Active: true}
		}, true, []string{"GetUser", "DisableDailyReminder"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := newFakeStore()
			tt.setup(s)
			usersBefore := len(s.users)

			found, err := NewDisableReminder(s, s).Execute(t.Context(), 500)
			if err != nil {
				t.Fatal(err)
			}
			if found != tt.wantFound {
				t.Errorf("found = %v, want %v", found, tt.wantFound)
			}
			if !slices.Equal(s.calls, tt.wantCalls) {
				t.Errorf("calls = %v, want %v", s.calls, tt.wantCalls)
			}
			if len(s.users) != usersBefore {
				t.Errorf("%d users, want %d: none created", len(s.users), usersBefore)
			}
			if !found {
				return
			}
			r := s.reminders[s.users[500].ID]
			if r.Active || !r.Schedule.Equal(london) {
				t.Errorf("reminder = %s %s, active %v; want it off, with its time and zone kept", r.Schedule.Time(), r.Schedule.Timezone(), r.Active)
			}
		})
	}
}
