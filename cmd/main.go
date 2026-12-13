package main

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"
	_ "time/tzdata" // zone rules for reminders, used when the image has no zone files

	"cubecrafter/app/adapter/discord"
	"cubecrafter/app/adapter/discord/gateway"
	"cubecrafter/app/adapter/postgres"
	"cubecrafter/app/endpoints"
	"cubecrafter/app/endpoints/command"
	platformconfig "cubecrafter/app/platform/config"
	"cubecrafter/app/usecase"
)

func main() {
	logger := slog.New(slog.NewTextHandler(os.Stderr, nil))
	if err := run(logger); err != nil {
		logger.Error("stopped", "err", err)
		os.Exit(1)
	}
}

// run starts the bot and blocks until it is told to stop. It never migrates
// the database: that is the separate cmd/migrate command.
func run(logger *slog.Logger) error {
	cfg, err := platformconfig.ReadConfig()
	if err != nil {
		return fmt.Errorf("load config: %w", err)
	}
	appID, err := cfg.Discord.AppID()
	if err != nil {
		return err
	}
	devGuildID, err := cfg.Discord.DevGuild()
	if err != nil {
		return err
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	// After the first signal, restore the default handling, so a second
	// Ctrl+C kills the process if shutdown is slow.
	context.AfterFunc(ctx, stop)

	// The pool comes up before the gateway, and closes after gw.Run returns,
	// which is after in-flight handlers have finished.
	pool, err := postgres.NewPool(ctx, cfg.Postgres.ConnString())
	if err != nil {
		return err
	}
	defer pool.Close()
	logger.Info("postgres pool ready",
		"host", cfg.Postgres.Host, "database", cfg.Postgres.Database, "conns", pool.Stat().TotalConns())
	db := postgres.NewClient(pool)

	rest := discord.NewClient(&http.Client{Timeout: 15 * time.Second}, cfg.Discord.Token)
	discordService := discord.NewService(rest)

	// Commands are registered on every start.
	// A dev guild gets them at once; without one they are registered globally.
	txm := db.TxManager()
	commands := command.All(command.Deps{
		AppID:         appID,
		SolveHistory:  usecase.NewSolveHistory(db, db),
		PersonalBests: usecase.NewShowPersonalBests(db, db),
		DeleteSolve:   usecase.NewDeleteSolve(txm),
		AdjustSolve:   usecase.NewAdjustSolve(txm),
	})
	if err := discordService.RegisterCommands(ctx, appID, devGuildID, command.Definitions(commands)); err != nil {
		return fmt.Errorf("register commands: %w", err)
	}
	if devGuildID != 0 {
		logger.Info("commands registered", "scope", "guild", "guild", devGuildID, "count", len(commands))
	} else {
		logger.Info("commands registered", "scope", "global", "count", len(commands))
	}

	router := endpoints.NewRouter(discordService, logger)
	router.Use(endpoints.LogCommands(db, logger))
	for _, c := range commands {
		router.Command(c.Definition.Name, c.Handler)
	}

	options := gateway.Options{
		Token:   cfg.Discord.Token,
		Intents: gateway.IntentGuilds,
		Info:    discordService,
		Logger:  logger,
		Presence: &gateway.PresenceRequest{
			Status:     gateway.StatusOnline,
			Activities: []gateway.ActivityRequest{{Name: "/scramble", Type: gateway.ActivityPlaying}},
		},
		Handler: router.HandleEvent,
	}
	gw := gateway.NewManager(options)
	return gw.Run(ctx)
}
