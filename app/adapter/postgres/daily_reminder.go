package postgres

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"

	"cubecrafter/app/domain/civil"
	"cubecrafter/app/domain/reminder"
)

// UpsertDailyReminder sets the user's reminder, creating it if needed. Setting
// it also turns it back on and clears last_sent_date, so a reminder moved to a
// later time, or to another zone, still fires today.
func (c *Client) UpsertDailyReminder(ctx context.Context, userID int64, s reminder.Schedule) error {
	query := `
		INSERT INTO daily_reminders (user_id, reminder_time, timezone)
		VALUES ($1, $2, $3)
		ON CONFLICT (user_id) DO UPDATE SET
			reminder_time  = EXCLUDED.reminder_time,
			timezone       = EXCLUDED.timezone,
			is_active      = true,
			last_sent_date = NULL,
			updated_at     = now()`
	_, err := c.db.Exec(ctx, query, userID, s.Time(), s.Timezone())
	if err != nil {
		return fmt.Errorf("postgres: upsert daily reminder: %w", err)
	}
	return nil
}

// GetDailyReminder returns the user's reminder, on or off. ok is false if they
// have never set one.
func (c *Client) GetDailyReminder(ctx context.Context, userID int64) (reminder.Reminder, bool, error) {
	query := `
		SELECT reminder_id, user_id, reminder_time, timezone, is_active,
		       last_sent_date, created_at, updated_at
		FROM daily_reminders
		WHERE user_id = $1`
	rows, err := c.db.Query(ctx, query, userID)
	if err != nil {
		return reminder.Reminder{}, false, fmt.Errorf("postgres: get daily reminder: %w", err)
	}
	row, ok, err := collectOne[DailyReminder](rows)
	if err != nil || !ok {
		if err != nil {
			err = fmt.Errorf("postgres: get daily reminder: %w", err)
		}
		return reminder.Reminder{}, false, err
	}
	r, err := row.toDomain()
	if err != nil {
		return reminder.Reminder{}, false, fmt.Errorf("postgres: get daily reminder: %w", err)
	}
	return r, true, nil
}

// DisableDailyReminder turns the user's reminder off. found is false if they
// have none.
func (c *Client) DisableDailyReminder(ctx context.Context, userID int64) (found bool, err error) {
	query := `
		UPDATE daily_reminders
		SET is_active = false, updated_at = now()
		WHERE user_id = $1`
	tag, err := c.db.Exec(ctx, query, userID)
	if err != nil {
		return false, fmt.Errorf("postgres: disable daily reminder: %w", err)
	}
	return tag.RowsAffected() > 0, nil
}

// activeReminderRow is one row of the active reminders query: the reminder and
// the Discord ID to send it to.
type activeReminderRow struct {
	DailyReminder
	DiscordID int64 `db:"discord_id"`
}

// ActiveDailyReminders returns every reminder that is on, with its user's
// Discord ID. A row whose stored time or zone no longer parses is left out, and
// its ID is returned in badIDs for the caller to log; one bad row doesn't stop
// the others.
func (c *Client) ActiveDailyReminders(ctx context.Context) (active []reminder.Active, badIDs []int64, err error) {
	query := `
		SELECT r.reminder_id, r.user_id, r.reminder_time, r.timezone, r.is_active,
		       r.last_sent_date, r.created_at, r.updated_at, u.discord_id
		FROM daily_reminders r
		JOIN users u ON u.user_id = r.user_id
		WHERE r.is_active
		ORDER BY r.reminder_id`
	rows, err := c.db.Query(ctx, query)
	if err != nil {
		return nil, nil, fmt.Errorf("postgres: active daily reminders: %w", err)
	}
	found, err := pgx.CollectRows(rows, pgx.RowToStructByName[activeReminderRow])
	if err != nil {
		return nil, nil, fmt.Errorf("postgres: active daily reminders: %w", err)
	}
	for _, row := range found {
		r, err := row.toDomain()
		if err != nil {
			badIDs = append(badIDs, row.ReminderID)
			continue
		}
		active = append(active, reminder.Active{Reminder: r, DiscordID: row.DiscordID})
	}
	return active, badIDs, nil
}

// MarkReminderSent records that the reminder fired on localDay, the user's
// local date (Schedule.LocalDate), not the UTC date.
func (c *Client) MarkReminderSent(ctx context.Context, reminderID int64, localDay civil.Date) error {
	query := `
		UPDATE daily_reminders
		SET last_sent_date = $2, updated_at = now()
		WHERE reminder_id = $1`
	_, err := c.db.Exec(ctx, query, reminderID, toPGNullDate(localDay))
	if err != nil {
		return fmt.Errorf("postgres: mark reminder %d sent: %w", reminderID, err)
	}
	return nil
}
