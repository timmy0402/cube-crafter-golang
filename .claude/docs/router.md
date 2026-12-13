# Router and slash commands

`app/endpoints` is the bot's inbound edge. It is the gateway's handler: it answers `INTERACTION_CREATE`, ignores every other event, and sends each command's reply as the interaction callback. Slash commands are registered with Discord every time the bot starts.

Fixed choices: one handler signature for every command, the router (not the handler) sends the callback, every user-visible string lives in `embed/`, and the middleware only logs commands.

References:
- <https://docs.discord.com/developers/interactions/receiving-and-responding>
- <https://docs.discord.com/developers/interactions/application-commands>

## Files

| File | Contents |
|---|---|
| `app/endpoints/router.go` | `Router`, `Handler`, `Middleware`, `Responder`, `HandleEvent`, `routeKey`, and the ephemeral error reply. Package doc. |
| `app/endpoints/middleware.go` | `CommandLogger` and `LogCommands`. |
| `app/endpoints/command/command.go` | `Command` (definition + handler), `Deps` and the four use-case interfaces it holds (`SolveHistory`, `PersonalBests`, `DeleteSolve`, `AdjustSolve`), `All` (every command), `Definitions`, and the replies `embedReply`, `textReply` (public) and `ephemeralReply`. Package doc. |
| `app/endpoints/command/options.go` | `puzzleOption` / `puzzleFrom` (the optional `puzzle` option, 3x3 when left out) and `timeIDOption` / `timeIDFrom` (the required integer `timeid`). |
| `app/endpoints/command/help.go`, `invite.go`, `time.go`, `personal_bests.go`, `delete_time.go`, `adjust_time.go` | One slash command each. |
| `app/endpoints/embed/` | `embed.go` (colors), `help.go`, `invite.go`, `error.go` (`UnknownCommand`, `CommandFailed`), `solve.go` (the solve commands' embeds and messages, `Seconds`, `Mean`). |
| `app/adapter/discord/interaction.go` | Received: the wire type `interactionCreateResponse` and its nested `…Response` structs, and the bot types `Interaction`, `User`, `CommandData`, `CommandOption`. `DecodeInteraction`. `CommandData.StringOption` and `IntOption`. `InteractionType` constants. |
| `app/adapter/discord/message.go` | Sent: `InteractionCallbackRequest`, `MessageRequest`, `EmbedRequest`, `EmbedFieldRequest`. `CallbackType` 4–7 and `MessageFlagEphemeral`. |
| `app/adapter/discord/command.go` | Sent: `ApplicationCommandRequest`, `CommandOptionRequest`, `OptionChoiceRequest`. `CommandType` and `OptionType` constants. |
| `app/adapter/discord/apiclient.go` | Raw calls: `CreateInteractionResponse`, `BulkOverwriteGlobalCommands`, `BulkOverwriteGuildCommands`, and `newJSONRequest`. |
| `app/adapter/discord/service.go` | `RespondInteraction` (implements `endpoints.Responder`) and `RegisterCommands`. `requestError` and `checkStatus(resp, route)`. |
| `app/platform/config/config.go` | `DiscordConfig.AppID()` and `DevGuild()`. |
| `cmd/main.go` | The wiring: registration, router, middleware, routes. |

**Dependencies:**
- `endpoints` imports `discord` for its types, `gateway` for `Event`, and `embed` for text.
- `command` imports `endpoints`, `discord`, `embed`, `usecase` (for the input and result types) and `domain/puzzle`. `embed` imports `discord` and the domain.
- `discord` never imports `endpoints`.
- The router reaches Discord and the database only through interfaces: `Responder` and `CommandLogger`. The handlers reach the use cases through the interfaces in `Deps`. `cmd/main.go` is the only place that chooses `*discord.Service`, `*postgres.Client` and the `*usecase.…` types for them.

## Wiring

```go
txm := db.TxManager()
commands := command.All(command.Deps{
    AppID:         appID,
    SolveHistory:  usecase.NewSolveHistory(db, db),
    PersonalBests: usecase.NewShowPersonalBests(db, db),
    DeleteSolve:   usecase.NewDeleteSolve(txm),
    AdjustSolve:   usecase.NewAdjustSolve(txm),
})
err := discordService.RegisterCommands(ctx, appID, devGuildID, command.Definitions(commands)) // 0 = global

router := endpoints.NewRouter(discordService, logger) // *discord.Service is the Responder
router.Use(endpoints.LogCommands(db, logger))         // *postgres.Client is the CommandLogger
for _, c := range commands {
    router.Command(c.Definition.Name, c.Handler)
}
gateway.Options{ /* … */ Handler: router.HandleEvent }
```

| Method | Behavior |
|---|---|
| `NewRouter(responder, logger)` | An empty router that answers through `responder`. |
| `Use(mw...)` | Wraps every handler. The first middleware added is the outermost, so it runs first. |
| `Command(key, h)` | Routes a command key to `h`. Panics if the key is registered twice. |
| `HandleEvent(ctx, ev)` | Satisfies `gateway.Handler`. The gateway calls it on a new goroutine for every dispatch. |

Register every route and middleware **before** `gw.Run`. The router has no lock: its maps are only read once the gateway is running.

## The path of one command

```
gateway read loop → own goroutine → Router.HandleEvent(ctx, ev)
  ev.Type != "INTERACTION_CREATE"      → Debug "gateway event", return
  discord.DecodeInteraction(ev.Data)   → error: Error "dropping interaction", return (no id/token to answer with)
  ctx capped at 15 min                 (the token's lifetime)
  in.Type != 2 (APPLICATION_COMMAND)   → Warn "unhandled interaction type", return
  key := routeKey(in.Data)             "help", "reminder set"
  no handler for key                   → reply ephemeral embed.UnknownCommand
  middleware chain → handler           error, panic or nil reply → Error "command failed",
                                         reply ephemeral embed.CommandFailed
  Responder.RespondInteraction         POST /interactions/{id}/{token}/callback, Discord answers 204
  Info "interaction handled"           command, user, guild, interaction, took
```

Unknown commands don't go through the middleware, so they aren't logged in `command_log`.

## Handlers

```go
type Handler func(ctx context.Context, in *discord.Interaction) (*discord.InteractionCallbackRequest, error)
```

- **Return the whole callback**, for now type 4 (`CallbackChannelMessage`) with a `MessageRequest`. The router sends it; a handler never calls the REST client to answer.
- **Return within 3 seconds.** Discord invalidates the token after that, and the user sees "This interaction failed". Anything that can be slower, like the Scrambler, needs deferral, which isn't built yet (see the last section).
- **Return an error** instead of building your own error message. The router logs it with the command, user and guild, and shows the user `embed.CommandFailed`, which only they can see. A panic is handled the same way, with the stack in the log.
- **Public or ephemeral.** A reply is public unless `Flags` has `discord.MessageFlagEphemeral`. `/help`, `/invite`, the `/time` and `/personal_bests` embeds and the "Successfully…" confirmations are public, as in the Python bot. A refusal or a "nothing to show" answer (`ephemeralReply`) is seen only by the user who used the command; the Python bot posted those publicly too, and the owner chose the change on 2026-12-12.
- **Expected refusals are replies, not errors.** A handler maps a use case's sentinel errors (`usecase.ErrSolveNotFound`, `solve.ErrAlreadyPlus2`, …) to an ephemeral message with `errors.Is`, and returns any other error to the router.
- **`in.User`** is the member's user in a server and the user in a DM. `in.GuildID` is 0 in a DM. Commands register without `contexts`, so global commands (production) also work in DMs with the bot. Guild commands (the test bot) never do: Discord says "Guild commands are not available in DMs", and `contexts` is "only for globally-scoped commands".
- **Text** goes in `embed/`, never in the handler.

### Options

`in.Data.StringOption(name)` and `in.Data.IntOption(name)` decode an option's raw JSON `Value`. They return `ok == false` when the user left the option out, and an error when the value has the wrong JSON type (a malformed payload, which the router answers with its error reply). Like `routeKey`, they look below a subcommand, so `/reminder set`'s options are found the same way.

The solve commands share two options from `options.go`: `puzzle`, optional, with the 11 puzzles as choices (label `Name()`, value `Key()`, as the Python bot's `PUZZLE_CHOICES`), read as 3x3 when left out; and `timeid`, a required **integer** (Python's was a string), so Discord itself rejects anything that isn't a number.

### Route keys

`routeKey` joins the command name with its subcommand group and subcommand, if it has them: `help`, `reminder set`, `a b c`. A subcommand is always the only option at its level, so the walk follows single `SUB_COMMAND_GROUP` (2) or `SUB_COMMAND` (1) options. Ordinary option values are never part of the key.

## Command log middleware

`LogCommands(cl, logger)` calls `LogCommand(ctx, name)` for every type-2 interaction, using the top-level name. `/reminder set` is logged as `reminder`. `LogCommand` writes `command_log` and bumps the month's `command_track` row in one statement (see the postgres adapter).

- **It never delays the reply.** The write runs on its own goroutine with `context.WithoutCancel` and a 5 s timeout, then `next` runs straight away.
- **It is best-effort**, like the Python helper. A failed write logs `endpoints: log command` at Warn, and the command still answers.
- **It isn't tracked at shutdown.** A write still running when the pool closes fails and is logged. That's harmless.
- **It doesn't call `EnsureUser`.** The use cases that need a user row create it themselves, inside their transaction (Build Plan 7.5).

## Registering commands

On every start, before the gateway connects, `cmd/main.go` sends a **bulk overwrite** with `command.Definitions(command.All(…))`, as the Python bot's `tree.sync()` does:

| `discord.dev_guild_id` | Request | When |
|---|---|---|
| set | `PUT /applications/{app}/guilds/{guild}/commands` | Testing with the test bot. Discord says guild commands "update instantly". They only appear in that server, never in DMs. |
| empty | `PUT /applications/{app}/commands` | Production. The docs give no propagation time for global commands. |

- **An overwrite replaces every command of that scope.** A command missing from `All` disappears from Discord.
- **A failure stops startup** (`register commands: …`), as an exception in the Python bot's `setup_hook` does. A 400 means a bad definition, and Discord's message is in the error.
- **Don't register both ways on one application.** If a server has guild commands and the application also has global ones, the server shows every command twice. The test bot should always use `dev_guild_id`.
- **Never start the bot on the production application before cutover.** The overwrite would replace the Python bot's live commands.
- **Limits from the docs:** 100 global slash commands, 25 options per command, and "200 application command creates per day, per guild".

`command.All` is the single list for both registration and routing, so a registered command can't be missing a handler. `TestAllDefinitionsAreValid` checks each definition against Discord's rules: a lowercase name matching `^[-_\p{L}\p{N}]{1,32}$`, a description of 1–100 characters, type 1, and a handler.

## Adding a command

1. Create `app/endpoints/command/<name>.go` with a function that returns a `Command{Definition, Handler}`. Look up the description in the Python bot's decorator.
2. Put its text in `app/endpoints/embed/<name>.go`.
3. Add it to `All`. If it needs something from the rest of the bot (a use case, the app ID), add a field to `Deps`, and fill it in `cmd/main.go`.
4. Add `<name>_test.go`. Run the handler (`runEmbedCommand` in `command_test.go` does it for a one-embed reply) and check the reply.
5. If it has subcommands, register one route per key (`"reminder set"`, `"reminder show"`). `Command` holds a single handler today, so a command with subcommands needs a small change: several handlers per definition.

## REST and errors

- **The callback isn't bound by the global rate limit.** Like every call, it goes through `Client.Do`, so a 429 is waited out and retried up to 3 times. The `bytes.Reader` body from `newJSONRequest` can be sent again.
- **The interaction token never reaches a log.** Errors name the route with placeholders (`POST /interactions/{id}/{token}/callback`) instead of the real path. `requestError` also unwraps `*url.Error`, which would otherwise repeat the full URL.
- **The HTTP client times out after 15 s** (`cmd/main.go`).

## Logs

At Info: `commands registered` once at boot (`scope=guild guild=… count=…` or `scope=global count=…`), then `endpoints: interaction handled` for every command, with `command`, `user`, `guild`, `interaction` and `took`.

At Warn and Error:

- `endpoints: unknown command` (Warn): a registered command with no route, for example one left over from an older registration.
- `endpoints: command failed` (Error): a handler error or panic. The panic's stack is in `err`.
- `endpoints: answer interaction` (Error): the callback failed. The user sees "This interaction failed".
- `endpoints: dropping interaction` (Error): the event couldn't be decoded or had no ID or token.
- `endpoints: unhandled interaction type` (Warn): a component or modal arrived, and those aren't routed yet.
- `endpoints: log command` (Warn): a command-log write failed.

## Testing

```sh
go test ./app/endpoints/... ./app/adapter/discord/ ./app/platform/config/
```

| File | Covers |
|---|---|
| `endpoints/router_test.go` | Routing by name and by subcommand; `routeKey`; other events, bad payloads and component clicks get no reply; an unknown command, an error, a panic and a nil reply each get an ephemeral error; middleware order; a duplicate route panics. |
| `endpoints/middleware_test.go` | The top-level name is logged; a failed write still replies; the write's context outlives the interaction's; component clicks aren't logged. |
| `endpoints/mock_test.go` | Helpers only: `fakeResponder`, `fakeCommandLogger`, `commandEvent` / `interactionEvent` (an `INTERACTION_CREATE` in a guild), `contentReply`, `discardLogger`. |
| `command/command_test.go` | Every definition is valid for Discord (names, descriptions, and every option: name, description, required before optional, at most 25 choices), names are unique, `Definitions` keeps order; the helpers `find` and `runEmbedCommand`. |
| `command/help_test.go`, `invite_test.go` | Public type-4 reply with one embed; title, color, the 11 `/help` fields (none inline), and the invite link with the app ID. |
| `command/time_test.go` | The `puzzle` option (11 choices, pyraminx → `PYRA`); 3x3 when left out; no user row and no history answered ephemerally; the embed's title, color and three inline fields (`+2` shown with its 2 s, DNF with its stopped time, a DNF average, N/A); a use case error and an unknown puzzle are errors. |
| `command/personal_bests_test.go` | No user row and no bests answered ephemerally; the gold embed, with N/A for an unset best and no inline field. |
| `command/delete_time_test.go`, `adjust_time_test.go` | `timeid` a required integer, `operation`'s two choices; the input passed to the use case; the public confirmation; each refusal mapped to its ephemeral message (wrapped errors too); the two `+2` refusals differ; a use case error, a missing `timeid` and an unknown operation are errors, with no use case call. |
| `command/mock_test.go` | Helpers only: the four fake use cases, `commandIn`, `strOpt`, `intOpt`, `run`, `wantText`, `wantEmbed`, `optionNamed`. |
| `embed/solve_test.go` | `Seconds` (padding, over a minute), `Mean` (DNF), how a `+2` and a DNF are shown, both `/adjust_time` confirmations. |
| `discord/interaction_test.go` | User from `member.user` in a server and from `user` in a DM; snowflakes; nested subcommand options with raw values; bad JSON, no ID, no token. `StringOption` / `IntOption`: found, left out, below a subcommand, and the wrong JSON type. |
| `discord/apiclient_test.go` | Method, path, `Content-Type` and JSON body of the callback and of both overwrites; the callback body is sent again after a 429. |
| `discord/service_test.go` | 204 and 200 succeed; a 400 carries Discord's message; the token appears in neither an error status nor a connection error; guild 0 uses the global path. |
| `discord/mock_test.go` | Helpers only: `testClient` (points the real `apiURL` at an `httptest` server), `recordingServer` (records the last request). |
| `config/config_test.go` | `AppID` and `DevGuild`: set, empty, not a number, negative. |

### Live check

Requires `config.yaml` with the **test bot's** `token` and `application_id`, and `dev_guild_id` set to the test server.

1. `go run ./cmd`: the logs show `postgres pool ready`, then `commands registered scope=guild guild=… count=6`, then `gateway: all shards ready`.
2. In the test server, `/help` shows a blue embed with 11 fields, and `/invite` shows a green embed whose link opens the bot's install page. The link needs Default Install Settings on the test app (Installation page). Each logs `endpoints: interaction handled`.
3. `SELECT command_name, usage_month, usage_count FROM command_track;` shows `help` and `invite`.
4. The solve commands need solves in the dev database, which only the timer (phase 5) creates, and a refused command creates no user row (the refusal rolls back `EnsureUser`). The vault note `Testing/Solve Commands Live Check.md` has the seed (`Testing/Solve Commands SQL/seed-solves.sql`, run with `-v me=<Discord ID>` into `postgres18`'s `cubecrafter`), a 15-step script with every expected reply, and the queries that check the database afterwards. Rows inserted by SQL have no `user_stats` row, so `/personal_bests` says there are none until an adjust or a delete recomputes them. Run on 2026-12-12: every reply and the final database state matched.

DMs can't be checked live with `dev_guild_id`, because guild commands don't appear there. `discord/interaction_test.go` covers a DM interaction (`user` instead of `member.user`, guild 0). A live DM check would need global registration on the test app, and then the test server shows every command twice until the global set is overwritten with an empty list.

## Not built yet

- **Deferral**, for anything that can pass 3 s (`/scramble`, `/sessions`, `/leaderboard`). The plan is a per-route option: the router sends type 5 at once, runs the handler, then sends the reply with `PATCH /webhooks/{app}/{token}/messages/@original`, so the handler signature stays the same.
- **Components and modals**, routed by a path-style `custom_id` (`timer/{id}/stop`, at most 100 characters). Interaction types 3 and 5 are logged and ignored today, and `Interaction.Data` only holds command data.
- **The modal callback (type 9)**, which needs its own data type (`custom_id`, `title`, `components`).
- **Followups and file uploads** (`multipart/form-data` with `payload_json`), for scramble images.
- **Several handlers per `Command`**, for subcommands (`/reminder`).
