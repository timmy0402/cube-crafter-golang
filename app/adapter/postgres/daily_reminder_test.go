package postgres

import (
	"slices"
	"testing"

	"cubecrafter/app/domain/reminder"
)

func mustSchedule(t *testing.T, hhmm, tz string) reminder.Schedule {
	t.Helper()
	s, err := reminder.ParseSchedule(hhmm, tz)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func getReminder(t *testing.T, c *Client, userID int64) reminder.Reminder {
	t.Helper()
	r, ok, err := c.GetDailyReminder(t.Context(), userID)
	if err != nil || !ok {
		t.Fatalf("GetDailyReminder = ok %v, err %v; want the reminder", ok, err)
	}
	return r
}

// TestDailyReminderLifecycle walks one reminder through set, sent, off and set
// again. Schedules are compared with Equal: == fails for loaded zones.
func TestDailyReminderLifecycle(t *testing.T) {
	c := newTestClient(t)
	userID := newUser(t, c, 42)

	if _, ok, err := c.GetDailyReminder(t.Context(), userID); err != nil || ok {
		t.Fatalf("GetDailyReminder before set = ok %v, err %v; want ok false", ok, err)
	}

	ny := mustSchedule(t, "09:00", "America/New_York")
	if err := c.UpsertDailyReminder(t.Context(), userID, ny); err != nil {
		t.Fatal(err)
	}
	r := getReminder(t, c, userID)
	if r.UserID != userID || !r.Schedule.Equal(ny) || !r.Active || !r.LastSent.IsZero() {
		t.Fatalf("new reminder = %+v, want 09:00 New York, active, never sent (NULL reads as zero)", r)
	}

	if err := c.MarkReminderSent(t.Context(), r.ID, dec8); err != nil {
		t.Fatal(err)
	}
	if got := getReminder(t, c, userID).LastSent; got != dec8 {
		t.Fatalf("LastSent = %s, want %s", got, dec8)
	}
	// The column holds that very date, whatever the session's time zone.
	var stored string
	if err := c.db.QueryRow(t.Context(), "SELECT last_sent_date::text FROM daily_reminders WHERE reminder_id = $1", r.ID).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if stored != "2026-12-08" {
		t.Fatalf("last_sent_date = %s, want 2026-12-08", stored)
	}

	if found, err := c.DisableDailyReminder(t.Context(), userID); err != nil || !found {
		t.Fatalf("DisableDailyReminder = %v, %v; want found", found, err)
	}
	if getReminder(t, c, userID).Active {
		t.Fatal("reminder still active after DisableDailyReminder")
	}

	// Setting it again turns it on and clears last_sent_date, so the new time
	// can fire today.
	la := mustSchedule(t, "21:30", "America/Los_Angeles")
	if err := c.UpsertDailyReminder(t.Context(), userID, la); err != nil {
		t.Fatal(err)
	}
	again := getReminder(t, c, userID)
	if again.ID != r.ID || !again.Schedule.Equal(la) || !again.Active || !again.LastSent.IsZero() {
		t.Fatalf("after second upsert = %+v, want reminder %d at 21:30 Los Angeles, active, never sent", again, r.ID)
	}
	if n := count(t, c, "daily_reminders"); n != 1 {
		t.Fatalf("daily_reminders has %d rows, want 1", n)
	}
}

func TestUpsertDailyReminderZeroSchedule(t *testing.T) {
	c := newTestClient(t)
	userID := newUser(t, c, 42)
	if err := c.UpsertDailyReminder(t.Context(), userID, reminder.Schedule{}); err == nil {
		t.Fatal("UpsertDailyReminder with the zero Schedule succeeded, want the CHECK to refuse it")
	}
}

func TestDisableDailyReminderMissing(t *testing.T) {
	c := newTestClient(t)
	userID := newUser(t, c, 42)
	if found, err := c.DisableDailyReminder(t.Context(), userID); err != nil || found {
		t.Fatalf("DisableDailyReminder with none = %v, %v; want not found", found, err)
	}
}

func TestActiveDailyReminders(t *testing.T) {
	c := newTestClient(t)
	on := newUser(t, c, 1)
	off := newUser(t, c, 2)
	broken := newUser(t, c, 3)

	tokyo := mustSchedule(t, "07:15", "Asia/Tokyo")
	for _, id := range []int64{on, off} {
		if err := c.UpsertDailyReminder(t.Context(), id, tokyo); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := c.DisableDailyReminder(t.Context(), off); err != nil {
		t.Fatal(err)
	}
	// A zone that no longer loads, written past the domain's validation.
	var brokenID int64
	err := c.db.QueryRow(t.Context(), `
		INSERT INTO daily_reminders (user_id, reminder_time, timezone)
		VALUES ($1, '08:00', 'Mars/Olympus_Mons')
		RETURNING reminder_id`, broken).Scan(&brokenID)
	if err != nil {
		t.Fatal(err)
	}

	active, badIDs, err := c.ActiveDailyReminders(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if len(active) != 1 || active[0].UserID != on || active[0].DiscordID != 1 || !active[0].Schedule.Equal(tokyo) {
		t.Fatalf("active = %+v, want only user %d (Discord ID 1) at 07:15 Tokyo", active, on)
	}
	if !slices.Equal(badIDs, []int64{brokenID}) {
		t.Fatalf("badIDs = %v, want [%d]", badIDs, brokenID)
	}
}
