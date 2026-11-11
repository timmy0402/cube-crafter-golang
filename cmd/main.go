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

	"cubecrafter/app/adapter/discord"
	"cubecrafter/app/adapter/discord/gateway"
	platformconfig "cubecrafter/app/platform/config"
)

func main() {
	logger := slog.New(slog.NewTextHandler(os.Stderr, nil))
	if err := run(logger); err != nil {
		logger.Error("bot stopped", "err", err)
		os.Exit(1)
	}
}

func run(logger *slog.Logger) error {
	cfg, err := platformconfig.ReadConfig()
	if err != nil {
		return fmt.Errorf("load config: %w", err)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	// After the first signal, restore the default handling, so a second
	// Ctrl+C kills the process if shutdown is slow.
	context.AfterFunc(ctx, stop)

	rest := discord.NewClient(&http.Client{Timeout: 15 * time.Second}, cfg.Discord.Token)
	discordService := discord.NewService(rest)
	options := gateway.Options{
		Token:   cfg.Discord.Token,
		Intents: gateway.IntentGuilds,
		Info:    discordService,
		Logger:  logger,
		Presence: &gateway.PresenceRequest{
			Status:     gateway.StatusOnline,
			Activities: []gateway.ActivityRequest{{Name: "/scramble", Type: gateway.ActivityPlaying}},
		},
		// Placeholder until the router (app/endpoints) exists.
		Handler: func(ctx context.Context, ev gateway.Event) {
			level := slog.LevelDebug
			if ev.Type == "INTERACTION_CREATE" {
				level = slog.LevelInfo
			}
			logger.Log(ctx, level, "gateway event", "type", ev.Type, "shard", ev.Shard, "seq", ev.Seq)
		},
	}
	gw := gateway.NewManager(options)
	return gw.Run(ctx)
}
