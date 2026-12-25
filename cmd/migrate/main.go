// Command migrate applies or reverts the database migrations in migrations/
// against the database in the config, which it finds as the bot does
// (config.Load). It is a deploy step, separate from the bot (cmd), which never
// migrates.
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"

	"cubecrafter/app/adapter/postgres"
	platformconfig "cubecrafter/app/platform/config"
)

const usage = "usage: go run ./cmd/migrate up|down"

func main() {
	logger := slog.New(slog.NewTextHandler(os.Stderr, nil))
	if err := run(logger, os.Args[1:]); err != nil {
		logger.Error("migrate failed", "err", err)
		os.Exit(1)
	}
}

// run applies every pending migration for "up", or reverts them all for
// "down".
func run(logger *slog.Logger, args []string) error {
	if len(args) != 1 || (args[0] != "up" && args[0] != "down") {
		return errors.New(usage)
	}
	direction := args[0]

	cfg, err := platformconfig.Load(context.Background(), logger)
	if err != nil {
		return fmt.Errorf("load config: %w", err)
	}
	if err := postgres.Migrate(cfg.Postgres.ConnString(), direction); err != nil {
		return err
	}
	logger.Info("migrations done", "direction", direction)
	return nil
}
