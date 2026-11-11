# CLAUDE.md

This file provides guidance to Claude Code (claude.ai/code) when working with code in this repository.

## Project context

Cube Crafter is a Discord bot for the speedcubing community (WCA scrambles, timer, solve history, Ao5/Ao12, OLL/PLL guides, daily competition). This repo is a **work-in-progress port of the Python bot** (https://github.com/timmy0402/cube-crafter), which remains the reference for feature behavior. The README's command table lists the target feature set; most of it is not implemented yet.

The build spec is the **Cube Crafter Build Plan**: https://claude.ai/artifact/J1YnY5bJWGCLecsw52tAdZ. Two decisions in it shape all new code:

- **No Discord library.** The bot runs its own gateway client (websocket, `github.com/coder/websocket`) for events and interactions, and its own REST client on `net/http`. Do not add disgo or discordgo.
- **PostgreSQL** via `pgx/v5` + `pgxpool`, migrations with `golang-migrate` (pgx/v5 driver) in `migrations/`. No SQL Server driver anywhere except the one-shot `cmd/migratedata` (Azure SQL → PostgreSQL copy at cutover).

Go 1.27.3, module `cubecrafter`. Prefer the standard library.

## Commands

```sh
go run ./cmd                     # run the bot (from repo root: config.yaml is read from the working directory)
go run ./cmd register            # planned: bulk-overwrite slash commands (deploy step, not on boot)
go build ./...
go test ./...
go test ./app/domain/solve -run TestAverageOf   # single test (pattern; no tests exist yet)
go vet ./...
```

## Layout

Everything lives under `app/` (not Go's `internal/`). Several folders exist but are still empty.

```
cmd/main.go              composition root; the only place implementations are wired
cmd/migratedata/         planned: one-shot Azure SQL → PostgreSQL copy
app/domain/              pure rules (puzzle, solve, challenge, reminder, user) — stdlib only
app/usecase/             planned (not created yet): use cases + ports.go interfaces
app/endpoints/           inbound: router.go, command/, component/, embed/, session/
app/adapter/discord/     REST client (apiclient.go); gateway/ subpackage for the websocket
app/adapter/postgres/    pgx repositories + TxManager
app/adapter/{scrambler,botlist,topgg,imaging}/
app/storage/             Azure Blob client (algorithm images)
app/catalog/             OLL/PLL data, embedded + preloaded images
app/platform/            config/, log/, scheduler/, shutdown/
```

## Architecture rules

- **Dependency direction:** `app/domain` imports only the stdlib. `app/usecase` depends on interfaces in `ports.go`, never on a concrete adapter. `app/endpoints`, `app/adapter/*` and `app/storage` import domain/usecase, never the reverse. A CI import-guard test is planned to enforce this.
- **Gateway** (`app/adapter/discord/gateway`): Hello → heartbeat with jitter → Identify. Track the sequence number. If no Heartbeat ACK arrives, treat the connection as dead and resume. On op 7 Reconnect, Resume via `resume_gateway_url`. On op 9 Invalid Session, resume when `d` is true, otherwise re-identify. Fail hard on close codes 4004 and 4010–4014. Intents: `GUILDS` only, with no privileged intents. Design for sharding (shard count from `GET /gateway/bot`). Presence/status rotation uses op 3. Implemented; read `.claude/docs/gateway.md` (files, API, reconnect rules, limits, shutdown, tests) before changing it.
- **Interactions** arrive as `INTERACTION_CREATE`. Answer via `POST /interactions/{id}/{token}/callback` within 3 s. Defer (type 5, or type 6 for component updates) for anything calling the Scrambler, then edit `PATCH /webhooks/{app_id}/{token}/messages/@original`. A modal (type 9) can't follow a deferral. Tokens last 15 minutes. Handle each interaction on its own goroutine so the heartbeat is never blocked.
- **Routing:** commands are routed by name and subcommand. Components and modals use a path-style `custom_id` (`timer/{id}/stop`, at most 100 chars). Handlers share one signature, and middleware logs commands and upserts `guild_members (user_id, guild_id)`, which is what `/leaderboard` reads instead of a member cache.
- **Exactly one replica.** A second one would open a second gateway session and answer everything twice. Timer sessions are also kept in memory.
- **REST client:** sends `Authorization: Bot …` and a `DiscordBot (url, version)` User-Agent, and on a 429 waits out `retry_after` (or the `Retry-After` header) and retries, up to 3 times. There is no per-bucket rate limiter.
- **Wire type names:** a struct that the bot sends to Discord ends in `Request` (`identifyRequest`, `PresenceRequest`), and one it receives ends in `Response` (`helloResponse`, `gatewayBotResponse`). This covers REST bodies and gateway payloads, including nested structs and test fakes. The suffix gives the direction only, so a gateway event that answers nothing is still a `Response`. Types the bot converts a body into (`BotInfo`, `Event`) get no suffix. Field names, enum types and constants keep plain names (`Options.Presence`, `ActivityType`).
- **Data conventions:**
  - Times are `integer` centiseconds (`raw_cs`) with a separate `penalty` text (`Completed` / `+2` / `DNF`); a `+2` is never folded into the stored time.
  - Personal bests are always recomputed from full history.
  - Snowflakes are `int64`/`bigint`, parsed from JSON strings.
  - Use `date`/`timestamptz` in UTC, and snake_case table names.
  - Solve-path writes run in one transaction.

## Testing

- Domain tests are table-driven and need no DB or network.
- Repository tests run against a real PostgreSQL container, not mocks.

## Config

`config.yaml` is gitignored (holds secrets). Copy `config.yaml.dist` to `config.yaml` and fill it in. The template has no `postgres` section yet, and `PostgresConfig` has no database name or sslmode. Compare against `app/platform/config/config.go`. The plan describes env-var config instead; that difference is known and not yet reconciled.
