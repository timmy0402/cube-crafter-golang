package main

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"
	_ "time/tzdata" // zone rules for reminders, used when the image has no zone files

	"cubecrafter/app/adapter/botlist"
	"cubecrafter/app/adapter/discord"
	"cubecrafter/app/adapter/discord/gateway"
	"cubecrafter/app/adapter/postgres"
	"cubecrafter/app/adapter/scrambler"
	"cubecrafter/app/adapter/topgg"
	"cubecrafter/app/catalog"
	"cubecrafter/app/endpoints"
	"cubecrafter/app/endpoints/command"
	"cubecrafter/app/endpoints/component"
	"cubecrafter/app/endpoints/event"
	"cubecrafter/app/endpoints/job"
	"cubecrafter/app/endpoints/levelrole"
	"cubecrafter/app/endpoints/session"
	platformconfig "cubecrafter/app/platform/config"
	"cubecrafter/app/platform/scheduler"
	"cubecrafter/app/storage"
	"cubecrafter/app/usecase"
)

// Shutdown timing. The whole shutdown takes at most 30 s; the deploy stops the
// container with a 35 s timeout before Docker kills it
// (deploy/lightsail/deploy.sh).
const (
	// shutdownGrace is how long commands still running get to finish after
	// the signal. The gateway then closes each shard, which can take up to its
	// 10 s write timeout, so the whole shutdown stays inside the 30 s.
	shutdownGrace = 20 * time.Second
	// callCutoff is when calls to the Scrambler and member-list fetches still
	// waiting are cut short (scrambler.Client.Stop, discord.MemberCache.Stop).
	// Their commands then answer with an error in place of "thinking…", before
	// shutdownGrace ends.
	callCutoff = 15 * time.Second
)

// memberCacheTTL is how long a server's member list is kept for /leaderboard.
// A member who joins within it appears once it runs out.
const memberCacheTTL = 5 * time.Minute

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
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	// After the first signal, restore the default handling, so a second
	// Ctrl+C kills the process if shutdown is slow.
	context.AfterFunc(ctx, stop)

	cfg, err := platformconfig.Load(ctx, logger)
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
	scramblerURL, err := cfg.Scrambler.URL()
	if err != nil {
		return err
	}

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
	scrambles := scrambler.NewClient(&http.Client{Timeout: scrambler.Timeout}, scramblerURL)
	logger.Info("scrambles come from", "url", scramblerURL.String())
	members := discord.NewMemberCache(discordService, memberCacheTTL)
	context.AfterFunc(ctx, func() {
		time.AfterFunc(callCutoff, func() {
			logger.Info("cutting short Scrambler calls and member-list fetches still running, for shutdown")
			scrambles.Stop()
			members.Stop()
		})
	})
	// The algorithm pictures load before anything can ask for them, so they
	// are only read afterwards.
	algorithms, err := algorithmImages(ctx, cfg.S3, logger)
	if err != nil {
		return err
	}
	// Timers live only in memory: a restart loses them.
	timers := session.NewStore(session.IdleTimeout, component.TimerExpired(discordService, logger))
	trainerCases := usecase.NewGetTrainerCase(scrambles)
	// Level roles. gw is set before the gateway connects, and so before any
	// command can ask for the bot's user ID.
	var gw *gateway.Manager
	roleManager := levelrole.Manager{Service: discordService, BotID: func() int64 { return gw.UserID() }}
	var roleSetup sync.Mutex
	syncRoles := usecase.NewSyncLevelRoles(db, discordService, roleManager, usecase.ClockFunc(time.Now))
	context.AfterFunc(ctx, syncRoles.Stop)
	levelRoles := levelrole.NewCheck(syncRoles, logger)
	commands := command.All(command.Deps{
		AppID:             appID,
		SolveHistory:      usecase.NewSolveHistory(db, db),
		PersonalBests:     usecase.NewShowPersonalBests(db, db),
		DeleteSolve:       usecase.NewDeleteSolve(txm),
		AdjustSolve:       usecase.NewAdjustSolve(txm),
		GetScramble:       usecase.NewGetScramble(scrambles),
		GetSessions:       usecase.NewGetSessions(scrambles),
		SolveScramble:     usecase.NewSolveScramble(scrambles),
		CheckSolution:     usecase.NewCheckSolution(scrambles),
		Leaderboard:       usecase.NewLeaderboard(members, db, usecase.ClockFunc(time.Now)),
		StartDaily:        usecase.NewStartDaily(db, db, db, usecase.ClockFunc(time.Now)),
		GetTrainerCase:    trainerCases,
		ShowReminder:      usecase.NewShowReminder(db, db),
		DisableReminder:   usecase.NewDisableReminder(db, db),
		EnableLevelRoles:  usecase.NewEnableLevelRoles(db, roleManager, &roleSetup, syncRoles.Resume),
		DisableLevelRoles: usecase.NewDisableLevelRoles(db, roleManager, &roleSetup),
		LevelRoles:        levelRoles,
		Timers:            timers,
		Algorithms:        algorithms,
	})
	definitions := command.Definitions(commands)
	if err := discordService.RegisterCommands(ctx, appID, devGuildID, definitions); err != nil {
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
		for key, h := range c.Routes() {
			router.Command(key, h)
		}
	}
	for _, rt := range component.All(component.Deps{
		Timers:         timers,
		RecordSolve:    usecase.NewRecordSolve(txm),
		LevelRoles:     levelRoles,
		SetReminder:    usecase.NewSetReminder(txm),
		GetTrainerCase: trainerCases,
		Algorithms:     algorithms,
	}) {
		router.Component(rt.Pattern, rt.Handler)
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
		Handler:       router.HandleEvent,
		ShutdownGrace: shutdownGrace,
	}
	gw = gateway.NewManager(options)
	router.OnGuildJoin(event.Welcome(discordService, gw, logger))

	// The jobs start once every shard is READY, and stop at shutdown, or when
	// the gateway stops for good. Their runs in progress end before the pool
	// closes.
	jobsCtx, stopJobs := context.WithCancel(ctx)
	defer stopJobs()
	clock := usecase.ClockFunc(time.Now)
	topggStats, botList := botListPosters(cfg, appID, devGuildID, logger)
	if botList != nil {
		// In the background, so a slow DiscordBotList doesn't delay the start.
		go postCommands(ctx, botList, definitions, logger)
	}
	jobs := scheduler.NewRunner(logger)
	jobs.StartWhen(jobsCtx, gw.Ready(), job.All(job.Deps{
		DailyScramble: usecase.NewGenerateDailyScramble(db, scrambles, clock),
		Reminders:     usecase.NewDispatchReminders(db, db, job.DMReminder{Sender: discordService}, clock),
		Gateway:       gw,
		TopGG:         topggStats,
		BotList:       botList,
		Pool: func() job.PoolStats {
			s := pool.Stat()
			return job.PoolStats{
				Total: s.TotalConns(), Acquired: s.AcquiredConns(), Idle: s.IdleConns(), Max: s.MaxConns(),
				Waits: s.EmptyAcquireCount(), WaitTime: s.EmptyAcquireWaitTime(),
			}
		},
		Timers: timers,
		Log:    logger,
	})...)

	err = gw.Run(ctx)
	stopJobs()
	jobs.Wait()
	return err
}

// botListTimeout bounds one post to a bot list.
const botListTimeout = 10 * time.Second

// discordBotList posts the server count and the commands to DiscordBotList.
// *botlist.Client satisfies it.
type discordBotList interface {
	job.StatsPoster
	PostCommands(ctx context.Context, cmds []discord.ApplicationCommandRequest) error
}

// botListPosters returns the clients that post to Top.gg and DiscordBotList.
// Each is nil, and posts nothing, unless its token is set and the commands are
// registered globally, which only production does. Top.gg knows the bot by its
// token alone, so a production token left in a development config would
// otherwise post the test bot's count to the production listing.
func botListPosters(cfg *platformconfig.Config, appID, devGuildID int64, logger *slog.Logger) (topggStats job.StatsPoster, botList discordBotList) {
	if devGuildID != 0 {
		logger.Info("bot-list posts off: commands are registered to a dev guild")
		return nil, nil
	}
	httpClient := &http.Client{Timeout: botListTimeout}
	if cfg.Topgg.Token != "" {
		topggStats = topgg.NewClient(httpClient, cfg.Topgg.Token)
	}
	if cfg.Botlist.Token != "" {
		botList = botlist.NewClient(httpClient, appID, cfg.Botlist.Token)
	}
	if topggStats == nil && botList == nil {
		logger.Info("bot-list posts off: no topgg or botlist token")
	}
	return topggStats, botList
}

// postCommands sends the commands to DiscordBotList, once per start: they only
// change with a new version of the bot. A failure is logged and not retried,
// so the bot's page keeps its old list until the next start.
func postCommands(ctx context.Context, list discordBotList, cmds []discord.ApplicationCommandRequest, logger *slog.Logger) {
	if err := list.PostCommands(ctx, cmds); err != nil {
		logger.Warn("commands not posted", "list", "botlist", "err", err)
		return
	}
	logger.Info("commands posted", "list", "botlist", "count", len(cmds))
}

// algorithmImages preloads the pictures /oll and /pll show, from the bucket in
// cfg. With no s3 section, or for any picture S3 fails to give, the commands
// show text only: a picture is never a reason not to start. A section filled
// in only partly is, since it is a typo to fix.
func algorithmImages(ctx context.Context, cfg platformconfig.S3Config, logger *slog.Logger) (catalog.Images, error) {
	enabled, err := cfg.Enabled()
	if err != nil {
		return catalog.Images{}, err
	}
	if !enabled {
		logger.Info("algorithm pictures off: no s3 section")
		return catalog.Images{}, nil
	}
	client, err := storage.NewClient(&http.Client{Timeout: 10 * time.Second}, storage.Config{
		Region:          cfg.Region,
		Bucket:          cfg.Bucket,
		AccessKeyID:     cfg.AccessKeyID,
		SecretAccessKey: cfg.SecretAccessKey,
		Endpoint:        cfg.Endpoint,
	})
	if err != nil {
		return catalog.Images{}, fmt.Errorf("config: s3: %w", err)
	}
	start := time.Now()
	images, report := catalog.Preload(ctx, client)
	attrs := []any{"loaded", report.Loaded, "missing", report.Missing, "took", time.Since(start).Round(time.Millisecond)}
	if report.Err != nil {
		logger.Warn("algorithm pictures loaded", append(attrs, "err", report.Err)...)
	} else {
		logger.Info("algorithm pictures loaded", attrs...)
	}
	return images, nil
}
