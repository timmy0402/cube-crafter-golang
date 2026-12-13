# Router and slash commands

`app/endpoints` is the bot's inbound edge. It is the gateway's handler: it answers `INTERACTION_CREATE`, ignores every other event, and sends each command's reply as the interaction callback. Slash commands are registered with Discord every time the bot starts.

Fixed choices: one handler signature for every command, the router (not the handler) sends the callback, every user-visible string lives in `embed/`, and the middleware only logs commands.

References:
- <https://docs.discord.com/developers/interactions/receiving-and-responding>
- <https://docs.discord.com/developers/interactions/application-commands>

## Files

| File | Contents |
|---|---|
| `app/endpoints/router.go` | `Router`, `Handler`, `Middleware`, `Responder`, `HandleEvent`, `Defer` (and its `deferral`), `routeKey`, and the error reply (ephemeral, unless the handler deferred). Package doc. |
| `app/endpoints/middleware.go` | `CommandLogger` and `LogCommands`. |
| `app/endpoints/command/command.go` | `Command` (definition + handler), `Deps` and the use-case interfaces it holds (`SolveHistory`, `PersonalBests`, `DeleteSolve`, `AdjustSolve`, `GetScramble`, `GetSessions`) plus `ImagePreparer`, `All` (every command), `Definitions`, and the replies `embedReply`, `textReply` (public) and `ephemeralReply`. Package doc. |
| `app/endpoints/command/options.go` | `puzzleOption` / `puzzleOptionOf` / `puzzleFrom` (the `puzzle` option, optional and 3x3 when left out unless a command sets `Required`) and `timeIDOption` / `timeIDFrom` (the required integer `timeid`). |
| `app/endpoints/command/help.go`, `invite.go`, `time.go`, `personal_bests.go`, `delete_time.go`, `adjust_time.go`, `scramble.go`, `sessions.go` | One slash command each. |
| `app/endpoints/embed/` | `embed.go` (colors), `help.go`, `invite.go`, `error.go` (`UnknownCommand`, `CommandFailed`), `solve.go` (the solve commands' embeds and messages, `Seconds`, `Mean`), `scramble.go` (`ScrambleFailed`, `TooManyScrambles`, the `/scramble` embed). |
| `app/adapter/discord/interaction.go` | Received: the wire type `interactionCreateResponse` and its nested `…Response` structs, and the bot types `Interaction`, `User`, `CommandData`, `CommandOption`. `DecodeInteraction`. `CommandData.StringOption` and `IntOption`. `InteractionType` constants. |
| `app/adapter/discord/message.go` | Sent: `InteractionCallbackRequest`, `MessageRequest` (with `Attachments` and `Files`), `AttachmentRequest`, `File`, `EmbedRequest`, `EmbedFieldRequest`, `EmbedImageRequest`. `CallbackType` 4–7 and `MessageFlagEphemeral`. |
| `app/adapter/discord/command.go` | Sent: `ApplicationCommandRequest`, `CommandOptionRequest` (with `MinValue` / `MaxValue`), `OptionChoiceRequest`. `CommandType` and `OptionType` constants. |
| `app/adapter/discord/apiclient.go` | Raw calls: `CreateInteractionResponse`, `EditOriginalInteractionResponse`, `BulkOverwriteGlobalCommands`, `BulkOverwriteGuildCommands`. `newMessageRequest` (JSON, or multipart with files), `withAttachments`, `newJSONRequest`. |
| `app/adapter/discord/service.go` | `RespondInteraction` and `EditOriginalResponse` (together they implement `endpoints.Responder`), and `RegisterCommands`. `requestError` and `checkStatus(resp, route)`. |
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
scrambles := scrambler.NewClient(&http.Client{Timeout: scrambler.Timeout})
commands := command.All(command.Deps{
    AppID:         appID,
    SolveHistory:  usecase.NewSolveHistory(db, db),
    PersonalBests: usecase.NewShowPersonalBests(db, db),
    DeleteSolve:   usecase.NewDeleteSolve(txm),
    AdjustSolve:   usecase.NewAdjustSolve(txm),
    GetScramble:   usecase.NewGetScramble(scrambles),
    GetSessions:   usecase.NewGetSessions(scrambles),
    ScrambleImage: imaging.Prepare,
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
  middleware chain → handler           (ctx carries the deferral: Defer(ctx) sends type 5 at once)
                                       error → Error "command failed"; with no reply (or a panic,
                                         or a nil reply) the reply is ephemeral embed.CommandFailed
  not deferred: RespondInteraction     POST /interactions/{id}/{token}/callback, Discord answers 204
  deferred:     EditOriginalResponse   PATCH /webhooks/{app}/{token}/messages/@original, 200
                                         (the ephemeral flag dropped: an edit can't change it)
  Info "interaction handled"           command, user, guild, interaction, took, deferred
```

Unknown commands don't go through the middleware, so they aren't logged in `command_log`.

## Handlers

```go
type Handler func(ctx context.Context, in *discord.Interaction) (*discord.InteractionCallbackRequest, error)
```

- **Return the whole callback**, for now type 4 (`CallbackChannelMessage`) with a `MessageRequest`. The router sends it; a handler never calls the REST client to answer.
- **Return within 3 seconds, or call `endpoints.Defer(ctx)` first.** Discord invalidates the token after 3 s, and the user sees "This interaction failed". A handler that calls another service, like the Scrambler, defers (see Deferral below).
- **Return an error** instead of building your own error message. The router logs it with the command, user and guild, and shows the user `embed.CommandFailed`, which only they can see. A panic is handled the same way, with the stack in the log.
- **An error with a reply** is logged, and the reply is sent instead of `CommandFailed`: for a failure the handler has its own words for. `/scramble` and `/sessions` return `embed.ScrambleFailed` together with the Scrambler's error, so the outage reaches the log.
- **Public or ephemeral.** A reply is public unless `Flags` has `discord.MessageFlagEphemeral`. `/help`, `/invite`, the `/time` and `/personal_bests` embeds and the "Successfully…" confirmations are public, as in the Python bot. A refusal or a "nothing to show" answer (`ephemeralReply`) is seen only by the user who used the command; the Python bot posted those publicly too, and the owner chose the change on 2026-12-12.
- **Expected refusals are replies, not errors.** A handler maps a use case's sentinel errors (`usecase.ErrSolveNotFound`, `solve.ErrAlreadyPlus2`, …) to an ephemeral message with `errors.Is`, and returns any other error to the router.
- **`in.User`** is the member's user in a server and the user in a DM. `in.GuildID` is 0 in a DM. Commands register without `contexts`, so global commands (production) also work in DMs with the bot. Guild commands (the test bot) never do: Discord says "Guild commands are not available in DMs", and `contexts` is "only for globally-scoped commands".
- **Text** goes in `embed/`, never in the handler.

### Options

`in.Data.StringOption(name)` and `in.Data.IntOption(name)` decode an option's raw JSON `Value`. They return `ok == false` when the user left the option out, and an error when the value has the wrong JSON type (a malformed payload, which the router answers with its error reply). Like `routeKey`, they look below a subcommand, so `/reminder set`'s options are found the same way.

The solve commands share two options from `options.go`: `puzzle`, optional, with the 11 puzzles as choices (label `Name()`, value `Key()`, as the Python bot's `PUZZLE_CHOICES`), read as 3x3 when left out; and `timeid`, a required **integer** (Python's was a string), so Discord itself rejects anything that isn't a number.

### Deferral

A handler that may take longer than 3 s calls `endpoints.Defer(ctx)` before the slow part. The first call sends the type-5 callback (`DEFERRED_CHANNEL_MESSAGE_WITH_SOURCE`), which shows "*bot* is thinking…"; later calls do nothing. When the handler returns, the router sends its reply's `MessageRequest` as an edit of that message, `PATCH /webhooks/{app}/{token}/messages/@original`, within the token's 15 minutes. The handler signature doesn't change, and a handler that never calls `Defer` is answered with type 4 as before.

- **The handler decides when, not the route.** A deferral fixes the reply's visibility. Discord: after a deferral, a follow-up "will function as Edit Original Interaction Response", and "the ephemeral flag will be ignored, and the value you provided in the initial defer response will be preserved." So everything after a public deferral is public. A handler refuses ephemerally **before** it defers: `/sessions` checks the per-puzzle cap (`puzzle.CheckSessions`), then defers, then calls the Scrambler. A per-route deferral, the earlier plan, would have made that refusal public, against the 2026-12-12 rule.
- **After a deferral, every reply is public**, the router's `CommandFailed` included. A handler's ephemeral reply after `Defer` is sent without the flag, with a Warn log.
- **If the deferral itself fails**, `Defer` returns the error and the router sends nothing more: the token is most likely spent.
- **Outside the router** (a handler's unit test) `Defer` does nothing and returns nil. `command/mock_test.go`'s `route` runs a command through a real router when a test needs the order of the calls.
- **Files.** A reply's `MessageRequest.Files` are uploaded as `multipart/form-data`: `payload_json`, then `files[n]`. The client fills `attachments` (`id` = n, `filename`), and an embed shows a file with `attachment://<name>`. This works on both the type-4 callback and the edit.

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

- **The callback and the edit aren't bound by the global rate limit.** Like every call, they go through `Client.Do`, so a 429 is waited out and retried up to 3 times. Both bodies from `newMessageRequest`, JSON or multipart, are a `bytes.Reader`, so they can be sent again in full, files included.
- **The interaction token never reaches a log.** Errors name the route with placeholders (`POST /interactions/{id}/{token}/callback`, `PATCH /webhooks/{app}/{token}/messages/@original`) instead of the real path. `requestError` also unwraps `*url.Error`, which would otherwise repeat the full URL.
- **The HTTP client times out after 15 s** (`cmd/main.go`).

## Logs

At Info: `commands registered` once at boot (`scope=guild guild=… count=…` or `scope=global count=…`), then `endpoints: interaction handled` for every command, with `command`, `user`, `guild`, `interaction`, `took` and `deferred`.

At Warn and Error:

- `endpoints: unknown command` (Warn): a registered command with no route, for example one left over from an older registration.
- `endpoints: command failed` (Error): a handler error or panic. The panic's stack is in `err`. `replied=true` when the handler's own reply was sent (such as the Scrambler being down).
- `endpoints: defer interaction` (Error): the type-5 callback failed, so nothing more is sent.
- `endpoints: ephemeral reply after a deferral is shown to everyone` (Warn): a handler returned an ephemeral reply after `Defer`; refuse before deferring instead.
- `endpoints: answer interaction` (Error): the callback or the edit failed (`deferred` says which). The user sees "This interaction failed", or "thinking…" that never ends.
- `endpoints: dropping interaction` (Error): the event couldn't be decoded or had no ID or token.
- `endpoints: unhandled interaction type` (Warn): a component or modal arrived, and those aren't routed yet.
- `endpoints: log command` (Warn): a command-log write failed.

## Testing

```sh
go test ./app/endpoints/... ./app/adapter/discord/ ./app/platform/config/
```

| File | Covers |
|---|---|
| `endpoints/router_test.go` | Routing by name and by subcommand; `routeKey`; other events, bad payloads and component clicks get no reply; an unknown command, an error, a panic and a nil reply each get an ephemeral error; middleware order; a duplicate route panics. Deferral: type 5 at the moment `Defer` is called, then an edit through the application's webhook; a second `Defer` sends nothing; an error, a nil reply, a reply without a message and a panic after `Defer` each edit in a public `CommandFailed`; an ephemeral reply after `Defer` loses its flag; a failed deferral sends nothing more; `Defer` outside the router is a no-op; no `Defer`, no edit. An error with a reply sends that reply, deferred or not. |
| `endpoints/middleware_test.go` | The top-level name is logged; a failed write still replies; the write's context outlives the interaction's; component clicks aren't logged. |
| `endpoints/mock_test.go` | Helpers only: `fakeResponder` (callbacks, edits, and their `order`), `fakeCommandLogger`, `commandEvent` / `interactionEvent` (an `INTERACTION_CREATE` in a guild), `contentReply`, `discardLogger`. |
| `command/sessions_test.go` | `puzzle` required with the six cubes, `count` a required integer 1–10; the scrambles joined by blank lines after a deferral; too many scrambles refused ephemerally **with no deferral** and no use case call; the Scrambler down; too long for a message fails; other errors. |
| `command/scramble_test.go` | `puzzle` required with 11 choices; after a deferral, the azure embed "Your PYRA Scramble" with `attachment://rubiks_cube.png` and the prepared picture as the file; the Scrambler down sends `ScrambleFailed` with no file; a picture that can't be prepared fails. |
| `command/command_test.go` | Every definition is valid for Discord (names, descriptions, and every option: name, description, required before optional, at most 25 choices), names are unique, `Definitions` keeps order; the helpers `find` and `runEmbedCommand`. |
| `command/help_test.go`, `invite_test.go` | Public type-4 reply with one embed; title, color, the 11 `/help` fields (none inline), and the invite link with the app ID. |
| `command/time_test.go` | The `puzzle` option (11 choices, pyraminx → `PYRA`); 3x3 when left out; no user row and no history answered ephemerally; the embed's title, color and three inline fields (`+2` shown with its 2 s, DNF with its stopped time, a DNF average, N/A); a use case error and an unknown puzzle are errors. |
| `command/personal_bests_test.go` | No user row and no bests answered ephemerally; the gold embed, with N/A for an unset best and no inline field. |
| `command/delete_time_test.go`, `adjust_time_test.go` | `timeid` a required integer, `operation`'s two choices; the input passed to the use case; the public confirmation; each refusal mapped to its ephemeral message (wrapped errors too); the two `+2` refusals differ; a use case error, a missing `timeid` and an unknown operation are errors, with no use case call. |
| `command/mock_test.go` | Helpers only: the six fake use cases, `commandIn`, `strOpt`, `intOpt`, `run`, `wantText`, `wantEmbed`, `optionNamed`, and `route` with `recordingResponder` (a command through a real router, recording callbacks and edits in order). |
| `embed/solve_test.go` | `Seconds` (padding, over a minute), `Mean` (DNF), how a `+2` and a DNF are shown, both `/adjust_time` confirmations. |
| `discord/interaction_test.go` | User from `member.user` in a server and from `user` in a DM; snowflakes; nested subcommand options with raw values; bad JSON, no ID, no token. `StringOption` / `IntOption`: found, left out, below a subcommand, and the wrong JSON type. |
| `discord/apiclient_test.go` | Method, path, `Content-Type` and JSON body of the callback, the edit and both overwrites; the callback body is sent again after a 429. With files: the multipart parts in order (`payload_json` with `attachments`, then `files[0]` with its name and `image/png`) on the edit and on the callback, the caller's message left unchanged, and the whole multipart body sent again after a 429. |
| `discord/service_test.go` | 204 and 200 succeed; a 400 carries Discord's message; the token appears in neither an error status nor a connection error, nor in a failed edit's 404; guild 0 uses the global path; the edit is a PATCH of `@original`. |
| `discord/mock_test.go` | Helpers only: `testClient` (points the real `apiURL` at an `httptest` server), `recordingServer` (records the last request). |
| `config/config_test.go` | `AppID` and `DevGuild`: set, empty, not a number, negative. |

### Live check

Requires `config.yaml` with the **test bot's** `token` and `application_id`, and `dev_guild_id` set to the test server.

1. `go run ./cmd`: the logs show `postgres pool ready`, then `commands registered scope=guild guild=… count=8`, then `gateway: all shards ready`.
2. In the test server, `/help` shows a blue embed with 11 fields, and `/invite` shows a green embed whose link opens the bot's install page. The link needs Default Install Settings on the test app (Installation page). Each logs `endpoints: interaction handled`.
3. `SELECT command_name, usage_month, usage_count FROM command_track;` shows `help` and `invite`.
4. The solve commands need solves in the dev database, which only the timer (phase 5) creates, and a refused command creates no user row (the refusal rolls back `EnsureUser`). The vault note `Testing/Solve Commands Live Check.md` has the seed (`Testing/Solve Commands SQL/seed-solves.sql`, run with `-v me=<Discord ID>` into `postgres18`'s `cubecrafter`), a 15-step script with every expected reply, and the queries that check the database afterwards. Rows inserted by SQL have no `user_stats` row, so `/personal_bests` says there are none until an adjust or a delete recomputes them. Run on 2026-12-12: every reply and the final database state matched.

DMs can't be checked live with `dev_guild_id`, because guild commands don't appear there. `discord/interaction_test.go` covers a DM interaction (`user` instead of `member.user`, guild 0). A live DM check would need global registration on the test app, and then the test server shows every command twice until the global set is overwritten with an empty list.

## Not built yet

- **Components and modals**, routed by a path-style `custom_id` (`timer/{id}/stop`, at most 100 characters). Interaction types 3 and 5 are logged and ignored today, and `Interaction.Data` only holds command data.
- **The modal callback (type 9)**, which needs its own data type (`custom_id`, `title`, `components`).
- **Follow-up messages** (`POST /webhooks/{app}/{token}`), a second message for one interaction. Nothing needs them yet; deferral and the timer's expiry use the edit of `@original`.
- **A deferral for component clicks** (type 6, `DEFERRED_UPDATE_MESSAGE`), for the timer's Confirm. `Defer` sends type 5 only.
- **Several handlers per `Command`**, for subcommands (`/reminder`).
