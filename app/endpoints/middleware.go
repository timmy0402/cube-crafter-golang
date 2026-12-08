package endpoints

import (
	"context"
	"log/slog"
	"time"

	"cubecrafter/app/adapter/discord"
)

// commandLogTimeout bounds one command-log write, which runs after the
// interaction's own context may have ended.
const commandLogTimeout = 5 * time.Second

// CommandLogger records one use of a slash command. *postgres.Client
// satisfies it.
type CommandLogger interface {
	LogCommand(ctx context.Context, name string) error
}

// LogCommands records every slash command by its top-level name. The write
// runs on its own goroutine, so it never delays the reply.
// A failure is logged and the command still runs.
func LogCommands(cl CommandLogger, logger *slog.Logger) Middleware {
	return func(next Handler) Handler {
		return func(ctx context.Context, in *discord.Interaction) (*discord.InteractionCallbackRequest, error) {
			if in.Type == discord.InteractionApplicationCommand {
				name := in.Data.Name
				go func() {
					ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), commandLogTimeout)
					defer cancel()
					if err := cl.LogCommand(ctx, name); err != nil {
						logger.Warn("endpoints: log command", "command", name, "err", err)
					}
				}()
			}
			return next(ctx, in)
		}
	}
}
