package postgres

import (
	"errors"
	"fmt"
	"net/url"

	"github.com/golang-migrate/migrate/v4"
	_ "github.com/golang-migrate/migrate/v4/database/pgx/v5" // registers pgx5://
	"github.com/golang-migrate/migrate/v4/source/iofs"

	"cubecrafter/migrations"
)

// Migrate applies the embedded migrations in migrations/ to the database at
// connString (a postgres:// URL). direction is "up", to apply every pending
// migration, or "down", to revert them all. Already being at the target is not
// an error. It runs as a deploy step (go run ./cmd/migrate up), never when the
// bot starts.
func Migrate(connString, direction string) (err error) {
	u, err := url.Parse(connString)
	if err != nil {
		return errors.New("postgres: migrate: connection string is not a URL")
	}
	// golang-migrate picks its driver by scheme; pgx5 is the pgx/v5 driver.
	u.Scheme = "pgx5"

	src, err := iofs.New(migrations.FS, ".")
	if err != nil {
		return fmt.Errorf("postgres: migrate: read migrations: %w", err)
	}
	m, err := migrate.NewWithSourceInstance("iofs", src, u.String())
	if err != nil {
		return fmt.Errorf("postgres: migrate: connect: %w", err)
	}
	defer func() {
		srcErr, dbErr := m.Close()
		if err == nil {
			err = errors.Join(srcErr, dbErr)
		}
	}()

	switch direction {
	case "up":
		err = m.Up()
	case "down":
		err = m.Down()
	default:
		return fmt.Errorf("postgres: migrate: unknown direction %q, want up or down", direction)
	}
	if err != nil && !errors.Is(err, migrate.ErrNoChange) {
		return fmt.Errorf("postgres: migrate %s: %w", direction, err)
	}
	return nil
}
