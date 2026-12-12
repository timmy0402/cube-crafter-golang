// Command migratedata copies the bot's data from Azure SQL into PostgreSQL,
// once, at cutover. It is the only code that talks to SQL Server.
//
//	go run ./cmd/migratedata check   lists every source row the copy would refuse; writes nothing
//	go run ./cmd/migratedata copy    empties PostgreSQL and copies everything in one transaction
//	go run ./cmd/migratedata parity  recomputes every personal best from the copy and reports differences
//
// The source is the azure_sql section of config.yaml, the target its postgres
// section. copy needs the target at the latest migration (go run ./cmd/migrate
// up). Its run time is the write freeze at cutover.
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	_ "time/tzdata" // reminder zones are checked against the embedded zone database

	"cubecrafter/app/adapter/postgres"
	platformconfig "cubecrafter/app/platform/config"
)

const usage = "usage: go run ./cmd/migratedata check|copy|parity"

// reportFile is where parity writes its mismatches, in the working directory.
const reportFile = "parity-report.csv"

func main() {
	logger := slog.New(slog.NewTextHandler(os.Stderr, nil))
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	if err := run(ctx, logger, os.Args[1:]); err != nil {
		logger.Error("migratedata failed", "err", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, logger *slog.Logger, args []string) error {
	if len(args) != 1 || (args[0] != "check" && args[0] != "copy" && args[0] != "parity") {
		return errors.New(usage)
	}
	cfg, err := platformconfig.ReadConfig()
	if err != nil {
		return fmt.Errorf("load config: %w", err)
	}

	switch args[0] {
	case "check":
		src, err := openSource(ctx, cfg)
		if err != nil {
			return err
		}
		defer src.Close()
		problems, err := check(ctx, src, os.Stdout)
		if err != nil {
			return err
		}
		if problems > 0 {
			return fmt.Errorf("%d rows can't be copied as they are (listed above)", problems)
		}
		logger.Info("every row can be copied")
		return nil

	case "copy":
		src, err := openSource(ctx, cfg)
		if err != nil {
			return err
		}
		defer src.Close()
		pool, err := postgres.NewPool(ctx, cfg.Postgres.ConnString())
		if err != nil {
			return err
		}
		defer pool.Close()
		return copyAll(ctx, pool, src, logger)

	case "parity":
		pool, err := postgres.NewPool(ctx, cfg.Postgres.ConnString())
		if err != nil {
			return err
		}
		defer pool.Close()
		res, err := parity(ctx, pool, postgres.NewClient(pool))
		if err != nil {
			return err
		}
		f, err := os.Create(reportFile)
		if err != nil {
			return err
		}
		if err := errors.Join(res.writeCSV(f), f.Close()); err != nil {
			return fmt.Errorf("write %s: %w", reportFile, err)
		}
		fmt.Println(res.summary())
		logger.Info("parity report written", "file", reportFile)
		return nil
	}
	return errors.New(usage)
}

func openSource(ctx context.Context, cfg *platformconfig.Config) (*sqlServer, error) {
	connString, err := cfg.AzureSQL.ConnString()
	if err != nil {
		return nil, err
	}
	return openSQLServer(ctx, connString)
}
