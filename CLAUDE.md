# CLAUDE.md

This file provides guidance to Claude Code (claude.ai/code) when working with code in this repository.

## Project context

Cube Crafter is a Discord bot for the speedcubing community (WCA scrambles, timer, solve history, Ao5/Ao12, OLL/PLL guides, daily competition). This repo is a **work-in-progress port of the Python bot** (https://github.com/timmy0402/cube-crafter), which remains the reference for feature behavior. The README's command table lists the target feature set; most of it is not implemented yet.

The build spec is the **Cube Crafter Build Plan**: https://claude.ai/artifact/J1YnY5bJWGCLecsw52tAdZ. Two decisions in it shape all new code:

- **No Discord library.** The bot runs its own gateway client (websocket, `github.com/coder/websocket`) for events and interactions, and its own REST client on `net/http`. Do not add disgo or discordgo.
- **PostgreSQL** via `pgx/v5` + `pgxpool`, migrations with `golang-migrate` (pgx/v5 driver) in `migrations/`. No SQL Server driver anywhere except the one-shot `cmd/migratedata` (Azure SQL → PostgreSQL copy at cutover).

Go 1.27.5, module `cubecrafter`. Prefer the standard library.

## Code Review Standards

- Only report a finding as a bug after checking it against the source and the Python bot's behavior. Never pass along unverified claims from a background review.
- Label each finding as BUG (incorrect behavior), RISK (possible edge case), or NIT (style/docs). Do not inflate nits into findings.
- When fixing a review finding, say whether the fix changes behavior or only changes docs/comments/tests. Do not describe a comment-only change as a 'fix'.

## Commands

```sh
go run ./cmd                     # run the bot (from repo root: config.yaml is read from the working directory)
go run ./cmd/migrate up          # apply migrations/ to the database in config.yaml (deploy step, never on boot); `down` reverts all
go run ./cmd/migratedata check   # one-shot Azure SQL → PostgreSQL copy: `check` lists refused rows, `copy` copies, `parity` reports bests
go build ./...
go test ./...
go test ./app/endpoints -run TestRouteKey   # single test (pattern)
go vet ./...
go run honnef.co/go/tools/cmd/staticcheck@2026.2.2 ./...   # the version CI runs
docker build -t cubecrafter .    # the image: the bot and migrate (see CI and image)
```

Slash commands are registered every time the bot starts, as the Python bot does: a bulk overwrite with `command.All`. With `discord.dev_guild_id` set they go to that server and update at once; empty registers them globally, which only production should do. Testing uses a separate test bot application. Never start the bot on the production application before cutover: the overwrite would replace the Python bot's live commands.

## Layout

Everything lives under `app/` (not Go's `internal/`).

```
cmd/main.go              composition root; the only place implementations are wired. Starts the bot, takes no arguments
cmd/migrate/             separate binary: applies or reverts migrations/ (`up` | `down`)
cmd/migratedata/         separate binary: one-shot Azure SQL → PostgreSQL copy at cutover (`check` | `copy` | `parity`); the only SQL Server code
app/domain/              pure rules, stdlib only: puzzle/ (the 11 puzzles), solve/ (penalties, Attempt, AverageOf, BestsFrom), civil/ (Date), challenge/ (DateFor, Rank), reminder/ (ParseSchedule, IsDue), user/
app/usecase/             ports.go (repository ports, Store, TxManager, TxFunc, ScrambleSource, MemberSource, Notifier, Clock/ClockFunc), the import guard, and one file per use case: SolveHistory, ShowPersonalBests, DeleteSolve, AdjustSolve, GetScramble, GetSessions, Leaderboard, RecordSolve, StartDaily, SetReminder, ShowReminder, DisableReminder, and the jobs' GenerateDailyScramble, DispatchReminders
app/endpoints/           inbound: router.go + pattern.go (component custom_id patterns) + middleware.go; command/ (one file per command, All), component/ (one file per component family: builders, custom IDs and routes together, All), session/ (the in-memory timer Store), job/ (the scheduled jobs, All), event/ (the welcome on joining a server), embed/ (every user-visible string)
app/adapter/discord/     REST client (apiclient.go, service.go with APIError, SendDM, SendMessage), interaction, message, component, channel and guild wire types, permissions.go, member_cache.go (MemberCache for /leaderboard); gateway/ subpackage for the websocket
app/adapter/postgres/    pgx Client (sqlclient.go), row structs (model.go), one query file per table, Migrate
migrations/              golang-migrate SQL pairs, one up/down pair per table, embedded (migrations.go)
app/adapter/scrambler/   Scrambler HTTP client (GetScramble, GetRelay): 60 s timeout, retries 5xx, Stop() cuts calls short 15 s into shutdown (cmd/main.go `callCutoff`, shared with MemberCache.Stop; ShutdownGrace 20 s, inside Container Apps' 30 s SIGKILL window); read .claude/docs/scrambler.md
app/adapter/imaging/     the scramble picture: 500x300, contrast x2, golden-tested against Pillow's output
app/adapter/{topgg,botlist}/   PostStats: Top.gg v1 (PATCH /projects/@me/metrics, Bearer) and DiscordBotList; production only
app/storage/             S3 client: GetObject signed with SigV4 on the stdlib (no AWS SDK); used once, at startup
app/catalog/             OLL/PLL algorithms (embedded algorithms.json), 15 + 3 groups, Preload of the 78 pictures into Images
app/platform/            config/; scheduler/ (Job, Every, DailyUTC, Runner: stdlib only)
```

## Architecture rules

- **Dependency direction:** `app/domain` imports only the stdlib. `app/usecase` depends on interfaces in `ports.go`, never on a concrete adapter. `app/endpoints`, `app/adapter/*` and `app/storage` import domain/usecase, never the reverse. `app/domain/domain_test.go` enforces the domain half: it fails on any import under `app/domain` that is neither stdlib nor another domain package. `app/usecase/usecase_test.go` enforces the other half: stdlib, domain and `app/usecase` only. Read `.claude/docs/domain.md` (puzzles, penalties, averages, bests, rounding, tests) before changing `app/domain`.
- **Gateway** (`app/adapter/discord/gateway`): Hello → heartbeat with jitter → Identify. Track the sequence number. If no Heartbeat ACK arrives, treat the connection as dead and resume. On op 7 Reconnect, Resume via `resume_gateway_url`. On op 9 Invalid Session, resume when `d` is true, otherwise re-identify. Fail hard on close codes 4004 and 4010–4014. Intents: `GUILDS` only, with no privileged intents. Design for sharding (shard count from `GET /gateway/bot`). Presence/status rotation uses op 3. Implemented; read `.claude/docs/gateway.md` (files, API, reconnect rules, limits, shutdown, tests) before changing it.
- **Interactions** arrive as `INTERACTION_CREATE`. Answer via `POST /interactions/{id}/{token}/callback` within 3 s. A handler that calls the Scrambler (or anything else slow) calls `endpoints.Defer(ctx)` first, which sends type 5; the router then sends the handler's reply as `PATCH /webhooks/{app_id}/{token}/messages/@original`. A deferral fixes the reply's visibility (Discord ignores the ephemeral flag after it), so refuse ephemerally **before** deferring; everything after it is public. For a component, `Defer` sends type 6 instead (no loading state), and the reply then edits the message the component is on. A component answers with type 7 (update its message), type 4 (a new message, such as an ephemeral refusal) or a bare type 6 (no change). A modal (type 9, `InteractionCallbackRequest.Modal`, text inputs inside Labels) can't follow a deferral. `endpoints.FollowUp(ctx, msg)` sends another message after the reply, only if the handler succeeded. Tokens last 15 minutes. Handle each interaction on its own goroutine so the heartbeat is never blocked.
- **Routing:** `endpoints.Router.HandleEvent` is the gateway handler. Commands are routed by name and subcommand (`"reminder set"`). Every handler is `func(ctx, *discord.Interaction) (*discord.InteractionCallbackRequest, error)`: the router sends the returned reply as the callback (or as the edit after `Defer`), and an unknown command, an error or a panic gets an error reply instead: ephemeral, but public after `Defer`, like every reply. An error returned **with** a reply is logged and that reply is sent, for failures the handler has its own words for (`embed.ScrambleFailed`). A reply's `MessageRequest.Files` go as multipart. `MessageRequest.Components` is `omitzero`: nil leaves a message's buttons on an edit, an empty non-nil slice removes them. `Attachments` works the same way for files: an edit with new `Files` replaces the old ones, nil with no `Files` keeps them, and an empty non-nil slice removes them. Middleware (`router.Use`) only logs commands (`LogCommands`, fire-and-forget), by route key with `_` (`reminder_set`, the names production's `command_log` holds); use cases call `EnsureUser` themselves. The router talks to Discord through its `Responder` interface, which `*discord.Service` satisfies. Components and modal submits are routed by a path-style `custom_id` pattern (`router.Component("timer/{id}/stop", h)`, a trailing `{tz...}` takes the rest with its slashes; at most 100 chars), the handler reads parts with `endpoints.PathValue(ctx, "id")`, and an unmatched ID gets the ephemeral `embed.UnknownComponent`. A command with subcommands sets `command.Command.Subcommands` instead of `Handler`, and `Routes()` gives the router its keys. Read `.claude/docs/router.md` (path of a command, handlers, deferral and files, registration, adding a command, tests) before changing it.
- **Use cases** (`app/usecase`): one struct per use case, a constructor that takes the narrowest ports it needs (a write takes `TxManager`), and an `Execute` that returns a plain result. A write runs in one `WithTx`, calls `EnsureUser` first, and returns refusals (`ErrSolveNotFound`, `ErrNotYourSolve`, the domain's `+2` guards) as sentinel errors from inside the transaction, so nothing it wrote survives, the user row included. Two exceptions: `DisableReminder` is a single `UPDATE` with no transaction and no `EnsureUser`, since a user with no row has no reminder to turn off; and `DispatchReminders` (the reminder job) writes only `MarkReminderSent`, one `UPDATE` per reminder, outside any transaction so none is held open across a Discord call. Bests are only written by `recomputeBests`. The handler maps the sentinels to ephemeral replies with `errors.Is` and returns any other error; successful replies are public (except `/reminder`'s and `/daily`'s, which are all ephemeral, as Python's; `/daily` answers without deferring, since a deferral would make its timer public). Handlers see each use case through a small interface in `command.Deps`. Read `.claude/docs/usecase.md` before changing it.
- **Server membership (`/leaderboard`):** there is no membership table. `discord.Service.GuildMemberIDs` pages REST `GET /guilds/{id}/members` (1000 per call, `after` = the highest ID of the previous page), `GuildName` reads `GET /guilds/{id}` for the title, and `discord.MemberCache` (the `usecase.MemberSource`) keeps both per guild for 5 minutes (`memberCacheTTL`), with a per-guild lock so concurrent callers make one fetch. Its sweep never removes an entry a call is using (the `callers` count), so a fetch in progress is never evicted; and `MemberCache.Stop()` cuts member fetches short with the Scrambler's, 15 s into shutdown (`callCutoff`). The `Leaderboard` query matches the IDs against `users.discord_id` as one array. The endpoint needs the Server Members intent enabled on the application (approved for production; switch it on for the test app); the gateway still identifies with `GUILDS` only. `/leaderboard` refuses in a DM before deferring; after the deferral everything is public, "No daily solves found for today." included. Read the "Server members" section of `.claude/docs/router.md`.
- **Timer** (`/stopwatch`, the buttons on `/scramble`, `/daily`): state in `session.Store` (Ready → Running → Review → Saving), buttons and routes `timer/{id}/{action}` in `component/timer.go`, Confirm through `usecase.RecordSolve`. Only the owner's clicks count; a refusal (`ErrGone`, `ErrNotOwner`, `ErrNotStarted`) is an ephemeral type 4, a click the state can't take (`ErrStale`, such as a second Confirm while saving) a bare type 6, and neither changes the timer. The 360 s timeout is idle time since the last click that changed the timer, and the timeout edit uses that click's token (a refusal's token edits its own message, so it is never kept). Stop builds the attempt with `solve.NewAttempt`. A daily timer carries its scramble's date (`DailyDate`, from `/daily`'s one read of the clock) and has no Delete. Read `.claude/docs/timer.md` before changing it, and `router.md`'s "The daily challenge" for `/daily`.
- **Algorithm guides** (`/oll`, `/pll`): public type 4, never deferred, since everything is in memory. Paging keeps all its state in the `custom_id` (`alg/{set}/{owner}` for the menu, `alg/{set}/{owner}/{group}/{page}/{back|next}` for the buttons), so it survives a restart and never expires; only the owner's clicks count. The 78 pictures load once at boot from S3 (`catalog.Preload`, called by `algorithmImages` in `cmd/main.go`); an empty `s3:` section or an S3 failure means text only, never a failed start, but a partly filled section stops startup. The key's policy must grant `s3:GetObject` on `arn:aws:s3:::<bucket>/*`: on the bucket ARN alone every GET is a 403. `catalog` and `storage` are stdlib only and don't import each other. Read `router.md`'s "The algorithm guides" before changing them.
- **Jobs** (`app/endpoints/job`, run by `app/platform/scheduler`): the daily scramble (at start and 00:00 UTC, retried every 5 min after a failure), the reminders (each minute), the status rotation (every 15 min, `GuildCount()` from the gateway), and the bot-list posts (hourly). They start once `gw.Ready()` closes, each runs once at start, runs of one job never overlap, and `cmd/main.go` waits for them (`jobs.Wait()`) before the pool closes; a job returns its failures for the scheduler to log. A reminder is marked sent (the user's local date) **before** its DM, so it is never sent twice, and "already played" is the UTC challenge date (Build Plan 14.11). **The bot-list posts run only when their token is set and `dev_guild_id` is empty** (`botListPosters`): Top.gg's v1 API knows the bot by its token alone, so a production token in a dev config posts the test bot's count to the production listing, which happened once on 2026-12-19. The welcome embed goes out on a `GUILD_CREATE` the gateway marks `Joined` (`router.OnGuildJoin`), in the system channel or the first text channel where the bot has View, Send and Embed Links. Read `.claude/docs/jobs.md` before changing them.
- **Exactly one replica.** A second one would open a second gateway session and answer everything twice. Timer sessions are also kept in memory.
- **REST client:** sends `Authorization: Bot …` and a `DiscordBot (url, version)` User-Agent, and on a 429 waits out `retry_after` (or the `Retry-After` header) and retries, up to 3 times. There is no per-bucket rate limiter. Errors name the route with placeholders (`POST /interactions/{id}/{token}/callback`), never the real path, so an interaction token can't reach a log.
- **Wire type names:** a struct that the bot sends to Discord ends in `Request` (`identifyRequest`, `PresenceRequest`), and one it receives ends in `Response` (`helloResponse`, `gatewayBotResponse`). This covers REST bodies and gateway payloads, including nested structs and test fakes. The suffix gives the direction only, so a gateway event that answers nothing is still a `Response`. Types the bot converts a body into (`BotInfo`, `Event`) get no suffix. Field names, enum types and constants keep plain names (`Options.Presence`, `ActivityType`).
- **Postgres adapter** (`app/adapter/postgres`): one `Client` built from a `*pgxpool.Pool` (`NewPool` pings at startup). Each table has a struct with `db` tags in `model.go` and its queries as `Client` methods in its own file (`User` → `user.go`: `GetUser`, `EnsureUser`). Method names include the table, since they share one receiver. Methods return domain types: each row struct has a `toDomain` method, and every attempt read back goes through `solve.NewAttempt`. `*Client` satisfies `usecase.Store` (checked at compile time). Transactions use `c.WithTx(ctx, func(tx *Client) error {…})`: `tx` runs every method in the transaction, so no method takes a tx parameter. A nested `WithTx` is a savepoint. Use cases get the same through `c.TxManager()`. A write use case calls `EnsureUser` first in its transaction: the upsert locks the user's row, so one user's writes run one at a time. Where a duplicate is an expected outcome (a second daily entry or scramble), use `ON CONFLICT DO NOTHING` and check the row count, never catch the unique violation: that would abort the surrounding transaction. Scan with `pgx.CollectOneRow`/`CollectRows` (or `collectOne`) + `pgx.RowToStructByName`, and prefix errors with `postgres:`. Read `.claude/docs/postgres.md` (methods, conversions, tests, `cmd/migratedata`) before changing it.
- **Data conventions:**
  - Times are `integer` centiseconds (`raw_cs`) with a separate `penalty` text (`Completed` / `+2` / `DNF`); a `+2` is never folded into the stored time. `solve.NewAttempt` truncates a single to the centisecond (WCA 9f1; the Python bot rounded). **Always build an `Attempt` with `NewAttempt`**, the timer's Stop included: `Raw` is exported, so a struct literal skips the truncation and the timer would show 12.35 where the database stores 12.34. `solve.AverageOf` rounds an average half up, at any length: WCA 9f2's whole seconds for 10 minutes and over isn't applied, as in Python. Every list of attempts is newest first (`solve_at DESC, time_id DESC`), for `AverageOf` and `BestsFrom` alike.
  - Personal bests are always recomputed from full history.
  - Snowflakes are `int64`/`bigint`, parsed from JSON strings.
  - Use `date`/`timestamptz` in UTC, and snake_case table names. One exception: `daily_reminders.last_sent_date` holds the user's *local* date (`reminder.Schedule.LocalDate`), because a reminder fires once per local day. Storing the UTC date there makes an evening reminder west of UTC fire only every other day.
  - Solve-path writes run in one transaction.

## Testing

- Domain tests are table-driven and need no DB or network.
- Repository tests (`app/adapter/postgres`, `cmd/migratedata`) run against a real PostgreSQL, not mocks. They read `TEST_DATABASE_URL` and skip when it is unset. Point it at a throwaway database, because the tests revert all migrations and truncate every table:
  ```sh
  docker run -d --rm --name cubecrafter-pg -e POSTGRES_PASSWORD=dev -e POSTGRES_DB=cubecrafter -p 5432:5432 postgres:18
  TEST_DATABASE_URL='postgres://postgres:dev@localhost:5432/cubecrafter?sslmode=disable' go test ./...
  ```
  Each of the two packages holds the advisory lock `testDBLock` for its whole run, so `go test ./...` runs them one after the other instead of truncating each other's tables. A new package with database tests takes the same lock in its `TestMain`. `cmd/migratedata`'s tests use an in-memory fake source, so they need no SQL Server.
  `-race` needs cgo. The Windows dev machine has it: gcc from `C:\msys64\ucrt64\bin` is on `PATH` and `CGO_ENABLED=1`.

## CI and image

- `.github/workflows/ci.yml` runs on every push and pull request to `main`: `gofmt`, `go mod tidy -diff`, `go vet`, staticcheck (pinned in the workflow, not in `go.mod`), and `go test -race -count=1 -v ./...` against a PostgreSQL 18 service container. A step after the tests fails if any test was skipped: a skip means the database tests didn't run. A test that skips on purpose would need that step changed. A second job builds the image and checks that both binaries start.
- There is no deploy or image-push workflow, on purpose: the Go bot must not deploy before cutover. The Python repo's workflow deploys to the production Container App on every push to its `main`.
- `Dockerfile`: `golang:1.27` builds `cmd` and `cmd/migrate` with `CGO_ENABLED=0` into `/usr/local/bin`, on `gcr.io/distroless/static:nonroot` (uid 65532, CA certificates and zone files, no shell). The working directory is `/config`, where `config.yaml` is mounted. A volume mounted there hides the folder's contents, so nothing else goes in it. `cmd/migratedata` isn't in the image, which keeps the SQL Server driver out. Run migrations from the same image with `--entrypoint /usr/local/bin/migrate … up`.
- `.dockerignore` keeps `config.yaml` (and `parity-report.csv`) out of the build context. Without it, `COPY . .` would put the bot token into the build stage.
- From Git Bash, set `MSYS_NO_PATHCONV=1` before `docker run --entrypoint /usr/local/bin/…`, or the path is rewritten to a Windows one.

## Config

`config.yaml` is gitignored (holds secrets). Copy `config.yaml.dist` to `config.yaml` and fill it in. `ReadConfig` fails if `postgres.host`, `username` or `database` is missing. The bot also needs `discord.application_id` (`DiscordConfig.AppID()`, checked in `cmd/main.go` so `cmd/migrate` works without it); `discord.dev_guild_id` is optional (`DevGuild()`, 0 when empty). `PostgresConfig.ConnString()` builds the escaped `postgres://` URL (`ssl_mode`: `disable` locally, `require` on Azure). The `azure_sql:` section is read only by `cmd/migratedata` (`AzureSQLConfig.ConnString()`, an encrypted `sqlserver://` URL); the bot ignores it. `azure_sql.trust_server_certificate: true` skips the certificate check, for a local SQL Server container's self-signed certificate only, never for Azure. The `s3:` section (`region`, `bucket`, `access_key_id`, `secret_access_key`, and `endpoint` only for S3-compatible storage) is where the bot preloads the algorithm pictures from; all empty turns them off, and `S3Config.Enabled()` fails on a section filled in only partly. Use a read-only key. `topgg.token` (a Top.gg **v1** project token; a legacy v0 token is refused) and `botlist.token` are used only when `dev_guild_id` is empty, that is in production (Jobs, above). The build plan says env vars and `DATABASE_URL`; this repo deliberately reads `config.yaml` instead, so deploying to Container Apps needs it mounted as a secret file.

## Status & Change Reporting

- Before summarizing project status or 'what changed today', run `git status` and `git diff --stat` and read the latest vault checkpoint. Do not rely on memory.
- Phase status comes from the Build Plan and checkpoint files.
- Phrase review stops as questions to the user (e.g., 'Ready for you to review X — want me to continue?'). Do not write them as commands or queries to run.
- Do not add tests (especially DB tests) beyond the plan without saying why first.

## Doc Sync Checklist (after each feature/phase)

1. Update docs/ for changed behavior
2. Update the Build Plan
3. Update the Obsidian vault checkpoint
4. Update the published artifact if one exists
