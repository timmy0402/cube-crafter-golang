# Router and slash commands

`app/endpoints` is the bot's inbound edge. It is the gateway's handler: it answers `INTERACTION_CREATE`, passes a `GUILD_CREATE` the gateway marked `Joined` to the `OnGuildJoin` handler (the welcome message, `jobs.md`), ignores every other event, and sends each handler's reply as the interaction callback. Slash commands are routed by name and subcommand; components (buttons, selects) and modal submits by their `custom_id`. Slash commands are registered with Discord every time the bot starts.

Fixed choices: one handler signature for every command and component, the router (not the handler) sends the callback, every user-visible string lives in `embed/`, and the middleware only logs commands.

References:
- <https://docs.discord.com/developers/interactions/receiving-and-responding>
- <https://docs.discord.com/developers/interactions/application-commands>
- <https://docs.discord.com/developers/components/reference>, `using-message-components`, `using-modal-components`
- <https://docs.discord.com/developers/resources/webhook> (Edit Webhook Message, which `@original` edits follow)

## Files

| File | Contents |
|---|---|
| `app/endpoints/router.go` | `Router` (`Command`, `Component`, `Use`, `OnGuildJoin`, `HandleEvent`), `Handler`, `GuildJoinHandler` (and `guildJoined`, which decodes the event), `Middleware`, `Responder`, `Defer` and `DeferPrivate` (and their `deferral`), `FollowUp` (and `followups`), `AfterReply` (and `afterReply`), `PathValue`, `route` (finds the handler of one interaction), `isReply`, `routeKey`, and the error reply (ephemeral, unless the handler deferred). Package doc. |
| `app/endpoints/pattern.go` | Component patterns: `componentRoute`, `patternPart`, `parsePattern`, `match`. |
| `app/endpoints/middleware.go` | `CommandLogger` and `LogCommands`. |
| `app/endpoints/command/command.go` | `Command` (definition, and `Handler` or `Subcommands`; `Routes` yields its router keys), `Deps` and the use-case interfaces it holds (`SolveHistory`, `PersonalBests`, `DeleteSolve`, `AdjustSolve`, `GetScramble`, `GetSessions`, `SolveScramble`, `CheckSolution`, `Leaderboard`, `StartDaily`, `GetTrainerCase`, `ShowReminder`, `DisableReminder`, `EnableLevelRoles`, `DisableLevelRoles`) plus `LevelRoles` (the check after a solve), `ImagePreparer`, `Timers` (the `*session.Store`) and `Algorithms` (the `catalog.Images` `/oll` and `/pll` show), `All` (every command), `Definitions`, and the replies `embedReply`, `textReply` (public) and `ephemeralReply`. Package doc. |
| `app/endpoints/command/options.go` | `puzzleOption` / `puzzleOptionOf` / `puzzleFrom` / `puzzleNamed` (the `puzzle` option, or another name such as `/stopwatch`'s `arg`, optional and 3x3 when left out unless a command sets `Required`) and `timeIDOption` / `timeIDFrom` (the required integer `timeid`). |
| `app/endpoints/command/help.go`, `invite.go`, `time.go`, `personal_bests.go`, `delete_time.go`, `adjust_time.go`, `scramble.go`, `sessions.go`, `solve.go`, `leaderboard.go`, `stopwatch.go`, `reminder.go`, `daily.go`, `algorithm.go`, `train.go` | One slash command each, except `algorithm.go`, which holds `/oll` and `/pll` (`oll` and `pll`, both built by `algorithms` from a `catalog.Set`). `stopwatch.go` also has `newTimer`, which `/scramble` and `/daily` use for their timers (`/daily` with the challenge's date, the others with a zero date). `reminder.go` is `/reminder`, the first command with `Subcommands`; its function is `dailyReminder`, because `reminder` is the domain package `command.go` imports. |
| `app/endpoints/component/` | Component routes: `component.go` (`Route`, `Deps`, `All`, the `RecordSolve`, `SetReminder` and `MessageEditor` interfaces, reply helpers), `timer.go` (the timer's buttons, routes and timeout edit; see `timer.md`), `reminder.go` (the reminder flow: `presetZones`, `TimezonePicker`, `RemindMeButton`, the menu, the two forms and their routes; see "The reminder flow"), `algorithm.go` (`AlgorithmView`, the group menu and the Back and Next routes, `algorithmUpdate`; see "The algorithm guides"), `train.go` (`TrainView`, and the Show algorithm and Next routes; see "The trainer"). |
| `app/endpoints/session/` | The timers kept in memory: `Store`, `Timer`, its states and refusals. See `timer.md`. |
| `app/endpoints/event/`, `app/endpoints/job/` | The welcome message on joining a server (`event.Welcome`) and the scheduled jobs (`job.All`). See `jobs.md`. |
| `app/endpoints/command/level_roles.go`, `app/endpoints/levelrole/` | `/level_roles`, and the level role check that four handlers run after their reply. See `level-roles.md`. |
| `app/endpoints/command/check.go` | `/check` (see Deferral); `checkMoves` reads a required text option. |
| `app/endpoints/embed/` | `embed.go` (colors, `ColorYellow` for OLL), `algorithm.go` (`AlgorithmNotYours`, `AlgorithmGroupPlaceholder`, `NoAlgorithmSelected`, `AlgorithmPage`), `train.go` (every `/train` string), `help.go`, `invite.go`, `error.go` (`UnknownCommand`, `CommandFailed`, `UnknownComponent`), `solve.go` (the solve commands' embeds and messages, `Seconds`, `Mean`), `level.go` (how a 3x3 level and the way to the next one are shown), `scramble.go` (`ScrambleFailed`, `TooManyScrambles`, the `/scramble` embed), `solution.go` (`SolutionFailed`, the `/solve` embed), `check.go` (`Checked`, `CheckFailed`), `leaderboard.go` (`GuildOnly`, `NoDailySolvesToday`, the `/leaderboard` embed, one line per member, which stops adding lines before the description passes Discord's 4,096 characters), `timer.go` (every timer string and embed), `reminder.go` (every `/reminder` reply: `PickTimezone`, `InvalidReminderTime`, `UnknownTimezone`, `ReminderSet`, `ReminderSettings`, the "no reminder" and failure lines), `daily.go` (`DailyNotGenerated`, `DailyReminderOffer`, `DailyAlreadyDone`), `jobs.go` (`DailyReminderDM`, `Statuses`), `welcome.go` (`Welcome`). |
| `app/adapter/discord/interaction.go` | Received: the wire type `interactionCreateResponse`, whose `data` stays raw until the type is known, then `commandDataResponse` (commands, autocomplete) or `componentDataResponse` (components, modal submits) with `submittedComponentResponse`, and the bot types `Interaction`, `User`, `CommandData`, `CommandOption`, `ComponentData` (`CustomID`, `Type`, `Values`, `Inputs`). `Interaction.MemberRoles` are the user's role IDs in the server. `DecodeInteraction`, `textInputs`. `CommandData.StringOption` and `IntOption`. `InteractionType` constants. |
| `app/adapter/discord/message.go` | Sent: `InteractionCallbackRequest` (with `Modal`, and a `MarshalJSON` that sends it as `data`), `MessageRequest` (with `Components`, `Attachments` and `Files`), `AttachmentRequest`, `File`, `EmbedRequest`, `EmbedFieldRequest`, `EmbedImageRequest`, `EmbedFooterRequest`. `CallbackType` 4–7 and 9, and `MessageFlagEphemeral`. |
| `app/adapter/discord/component.go` | Sent: `ComponentRequest` (the interface), `ActionRowRequest`, `ButtonRequest` (`ButtonStyle` 1–4), `EmojiRequest`, `StringSelectRequest`, `SelectOptionRequest`, `LabelRequest`, `TextInputRequest` (`TextInputStyle`), `ModalRequest`. `ComponentType` constants. Each component's `MarshalJSON` writes its `type`. |
| `app/adapter/discord/command.go` | Sent: `ApplicationCommandRequest` (with `DefaultMemberPermissions`), `CommandOptionRequest` (with `MinValue` / `MaxValue` for an integer, `MaxLength` for a string), `OptionChoiceRequest`. `CommandType` and `OptionType` constants. |
| `app/adapter/discord/apiclient.go` | Raw calls: `CreateInteractionResponse`, `EditOriginalInteractionResponse`, `CreateFollowupMessage`, `BulkOverwriteGlobalCommands`, `BulkOverwriteGuildCommands`, `ListGuildMembers`, `GetGuild`, `CreateDM`, `CreateMessage`, and for level roles `GetGuildMember`, `AddGuildMemberRole`, `RemoveGuildMemberRole`, `ListGuildRoles`, `CreateGuildRole`, `DeleteGuildRole`. `newMessageRequest` (JSON, or multipart with files), `withAttachments`, `newJSONRequest`. |
| `app/adapter/discord/service.go` | `RespondInteraction`, `EditOriginalResponse` and `SendFollowup` (together they implement `endpoints.Responder`), and `RegisterCommands`. For `/leaderboard`: `GuildMemberIDs` (pages the member list) and `GuildName`. For the jobs and the welcome: `SendDM` and `SendMessage`. For level roles: `GuildMember` (one member's roles, and whether they are `pending`), `AddMemberRole`, `RemoveMemberRole`, `GuildRoles`, `CreateRole`, `DeleteRole`. `requestError`, and `checkStatus(resp, route)`, which returns an `*APIError` (route, status, Discord's JSON `code`; it matches `usecase.ErrRateLimited` for a 429, `usecase.ErrRecipientUnreachable` for codes 50007 and 50278, `ErrMissingPermission` for any other 403, and `ErrUnknownGuild`, `ErrUnknownMember`, `ErrUnknownRole` and `ErrTooManyRoles` for theirs: `level-roles.md`). |
| `app/adapter/discord/channel.go`, `guild.go`, `permissions.go` | `ChannelType`, `OverwriteType`, the wire types `createDMRequest` and `channelResponse`; `GuildCreate` and `DecodeGuildCreate`; `Permissions` and `GuildCreate.ChannelPermissions`. See `jobs.md`, "The welcome message". |
| `app/adapter/discord/member_cache.go` | `MemberCache` (`usecase.MemberSource`): each guild's name and member IDs, kept for 5 minutes. `GuildSource`, which `*Service` satisfies. See "Server members" below. |
| `app/catalog/` | `catalog.go`: the OLL, PLL and F2L algorithms (`algorithms.json`, compiled in), `Set`, `Sets` (OLL and PLL: the guides and the preload), `TrainerSets` (all three), `Case`, `CaseIDs`, `FindCase`, `Group`, `groupCases`, `Groups`, `GroupBySlug`. `preload.go`: `Images`, `ObjectSource`, `ObjectKey`, `Preload` and its `Report`. Standard library only. See "The algorithm guides". |
| `app/storage/` | `client.go`: `Client.GetObject`, one signed S3 GET, and `*Error`. |
| `app/platform/sigv4/` | AWS Signature Version 4 on the standard library, shared by `app/storage` and `app/platform/secrets` (`config.md`). |
| `app/platform/config/config.go` | `Load`: the settings, from the file or from AWS Secrets Manager (`config.md`). `DiscordConfig.AppID()` and `DevGuild()`; `S3Config.Enabled()`. |
| `cmd/main.go` | The wiring: the picture preload (`algorithmImages`), registration, router, middleware, routes, the welcome handler, and the jobs (`botListPosters`; see `jobs.md`). |

**Dependencies:**
- `endpoints` imports `discord` for its types, `gateway` for `Event`, and `embed` for text.
- `command` imports `endpoints`, `discord`, `embed`, `usecase` (for the input and result types), `domain/puzzle`, and `component` and `session` for the timer. `component` imports `endpoints`, `discord`, `embed`, `session`, `usecase` and the domain, never `command`. `session` imports only the domain. `embed` imports `discord` and the domain. `command`, `component` and `embed` also import `catalog` for `/oll`, `/pll` and `/train`.
- `catalog` imports only the standard library, `storage` that and `platform/sigv4`, and neither imports the other: `catalog.Preload` reads through its own `ObjectSource` interface, which `*storage.Client` satisfies, and `cmd/main.go` joins them.
- `levelrole` imports `endpoints` (for `AfterReply`), `discord`, `embed`, `usecase` and `domain/level`. `command` and `component` import it.
- `event` imports `endpoints` (for `GuildJoinHandler`), `discord` and `embed`. `job` imports `discord`, `gateway`, `embed`, `usecase` (for the result types) and `platform/scheduler`, which imports only the standard library. Neither is imported by `command` or `component`.
- `discord` never imports `endpoints`.
- The router reaches Discord and the database only through interfaces: `Responder` and `CommandLogger`. The handlers reach the use cases through the interfaces in `Deps`. `cmd/main.go` is the only place that chooses `*discord.Service`, `*postgres.Client` and the `*usecase.…` types for them.

## Wiring

```go
txm := db.TxManager()
scrambles := scrambler.NewClient(&http.Client{Timeout: scrambler.Timeout}, scramblerURL)
algorithms, err := algorithmImages(ctx, cfg.S3, logger) // catalog.Images; the zero value with no s3 section
commands := command.All(command.Deps{
    AppID:         appID,
    SolveHistory:  usecase.NewSolveHistory(db, db),
    PersonalBests: usecase.NewShowPersonalBests(db, db),
    DeleteSolve:   usecase.NewDeleteSolve(txm),
    AdjustSolve:   usecase.NewAdjustSolve(txm),
    GetScramble:   usecase.NewGetScramble(scrambles),
    GetSessions:   usecase.NewGetSessions(scrambles),
    CheckSolution: usecase.NewCheckSolution(scrambles),
    Leaderboard: usecase.NewLeaderboard(
        discord.NewMemberCache(discordService, memberCacheTTL), db, usecase.ClockFunc(time.Now)),
    StartDaily:      usecase.NewStartDaily(db, db, db, usecase.ClockFunc(time.Now)),
    ShowReminder:    usecase.NewShowReminder(db, db),
    DisableReminder: usecase.NewDisableReminder(db, db),
    EnableLevelRoles:  usecase.NewEnableLevelRoles(db, roleManager, &roleSetup, syncRoles.Resume), // level-roles.md
    DisableLevelRoles: usecase.NewDisableLevelRoles(db, roleManager, &roleSetup),
    LevelRoles:        levelRoles, // levelrole.NewCheck(syncRoles, logger), shared with the component routes
    Timers:          timers, // session.NewStore(session.IdleTimeout, component.TimerExpired(discordService, logger))
    GetTrainerCase:  trainerCases, // usecase.NewGetTrainerCase(scrambles), shared with the component routes
    Algorithms:      algorithms,
})
err := discordService.RegisterCommands(ctx, appID, devGuildID, command.Definitions(commands)) // 0 = global

router := endpoints.NewRouter(discordService, logger) // *discord.Service is the Responder
router.Use(endpoints.LogCommands(db, logger))         // *postgres.Client is the CommandLogger
for _, c := range commands {
    for key, h := range c.Routes() { // "help"; or "reminder set", "reminder show", …
        router.Command(key, h)
    }
}
for _, rt := range component.All(component.Deps{
    Timers:      timers,
    RecordSolve: usecase.NewRecordSolve(txm),
    LevelRoles:  levelRoles,
    SetReminder: usecase.NewSetReminder(txm),
    GetTrainerCase: trainerCases,
    Algorithms:  algorithms,
}) {
    router.Component(rt.Pattern, rt.Handler) // "timer/{id}/start", …, "reminder/time/{tz...}", …, "alg/{set}/{owner}", …, "train/show/{set}/{case}", …
}
gw = gateway.NewManager(gateway.Options{ /* … */ Handler: router.HandleEvent }) // declared earlier: the level role manager asks it for the bot's user ID
router.OnGuildJoin(event.Welcome(discordService, gw, logger)) // gw knows the bot's user ID
// … then the jobs, started once gw is READY (jobs.md, "Wiring")
```

| Method | Behavior |
|---|---|
| `NewRouter(responder, logger)` | An empty router that answers through `responder`. |
| `Use(mw...)` | Wraps every handler, components included. The first middleware added is the outermost, so it runs first. |
| `Command(key, h)` | Routes a command key to `h`. Panics if the key is registered twice. |
| `Component(pattern, h)` | Routes the components and modal submits whose `custom_id` matches `pattern` to `h` (see "Components and modals"). Panics on a malformed pattern, or one registered twice. |
| `OnGuildJoin(h)` | Calls `h` with the decoded `discord.GuildCreate` of each server the bot is added to (`ev.Joined`), under a 30 s timeout. |
| `HandleEvent(ctx, ev)` | Satisfies `gateway.Handler`. The gateway calls it on a new goroutine for every dispatch. |

Register every route and middleware **before** `gw.Run`. The router has no lock: its maps are only read once the gateway is running.

## The path of one interaction

```
gateway read loop → own goroutine → Router.HandleEvent(ctx, ev)
  GUILD_CREATE with ev.Joined          → DecodeGuildCreate → the OnGuildJoin handler, return
  ev.Type != "INTERACTION_CREATE"      → Debug "gateway event", return
  discord.DecodeInteraction(ev.Data)   → error: Error "dropping interaction", return (no id/token to answer with)
  ctx capped at 15 min                 (the token's lifetime)
  route(in) by in.Type:
    2 APPLICATION_COMMAND              key := routeKey(in.Data): "help", "reminder set"; Defer sends type 5
                                         (DeferPrivate: with the ephemeral flag)
    3 MESSAGE_COMPONENT                first pattern matching in.Component.CustomID; Defer sends type 6
    5 MODAL_SUBMIT                     same; Defer sends type 5 (a modal submit has no message to edit)
    anything else (autocomplete)       → Warn "unhandled interaction type", return
  no handler                           → reply ephemeral embed.UnknownCommand / embed.UnknownComponent
  middleware chain → handler           (ctx carries the deferral, the follow-ups and the PathValues)
                                       error → Error "command failed" / "component failed"; with no reply
                                         (or a panic, or a nil reply) the reply is ephemeral embed.CommandFailed
  not deferred: RespondInteraction     POST /interactions/{id}/{token}/callback, Discord answers 204
  deferred:     EditOriginalResponse   PATCH /webhooks/{app}/{token}/messages/@original, 200
                                         (the ephemeral flag dropped: an edit can't change it);
                                         a bare type-6 reply sends nothing more; a modal can't follow a
                                         deferral, so the edit is CommandFailed instead
  handler returned no error, reply sent → SendFollowup for each FollowUp, in order
  Info "interaction handled"           command or component, user, guild, interaction, took, deferred
  handler returned no error            → each AfterReply function, in order, even if the reply couldn't be sent
```

Unknown commands and components don't go through the middleware, so they aren't logged in `command_log`.

## Handlers

```go
type Handler func(ctx context.Context, in *discord.Interaction) (*discord.InteractionCallbackRequest, error)
```

- **Return the whole callback.** The router sends it; a handler never calls the REST client to answer. A command answers with type 4 (`CallbackChannelMessage`) and a `MessageRequest`. A component answers with type 7 (`CallbackUpdateMessage`), which edits the message the component is on, or type 4 for a new message (an ephemeral refusal), or a bare type 6 (`CallbackDeferredUpdateMessage`, no `Data`), which acknowledges the click and changes nothing. A command or a component can answer with a modal: type 9 (`CallbackModal`) with `Modal` set. A modal submit answers with type 4 (or type 7 when the modal came from a component on a message to update).
- **Return within 3 seconds, or call `endpoints.Defer(ctx)` first.** Discord invalidates the token after 3 s, and the user sees "This interaction failed". A handler that calls another service, like the Scrambler, defers (see Deferral below).
- **Return an error** instead of building your own error message. The router logs it with the command, user and guild, and shows the user `embed.CommandFailed`, which only they can see. A panic is handled the same way, with the stack in the log.
- **An error with a reply** is logged, and the reply is sent instead of `CommandFailed`: for a failure the handler has its own words for. `/scramble` and `/sessions` return `embed.ScrambleFailed` together with the Scrambler's error, so the outage reaches the log.
- **Public or ephemeral.** A reply is public unless `Flags` has `discord.MessageFlagEphemeral`. `/help`, `/invite`, the `/time` and `/personal_bests` embeds and the "Successfully…" confirmations are public, as in the Python bot. A refusal or a "nothing to show" answer (`ephemeralReply`) is seen only by the user who used the command; the Python bot posted those publicly too, and the owner chose the change on 2026-12-12. A command that defers can't keep that rule once it has deferred: `/leaderboard`'s "No daily solves found for today." comes after its deferral, so it is public, as in Python (decided 2026-12-13).
- **Expected refusals are replies, not errors.** A handler maps a use case's sentinel errors (`usecase.ErrSolveNotFound`, `solve.ErrAlreadyPlus2`, …) to an ephemeral message with `errors.Is`, and returns any other error to the router.
- **`in.User`** is the member's user in a server and the user in a DM. `in.GuildID` is 0 in a DM, and a command that needs a server refuses there before anything else: `/leaderboard` answers `embed.GuildOnly`, ephemerally (Python's crashed). Commands register without `contexts`, so global commands (production) also work in DMs with the bot. Guild commands (the test bot) never do: Discord says "Guild commands are not available in DMs", and `contexts` is "only for globally-scoped commands".
- **Text** goes in `embed/`, never in the handler.

### Options

`in.Data.StringOption(name)` and `in.Data.IntOption(name)` decode an option's raw JSON `Value`. They return `ok == false` when the user left the option out, and an error when the value has the wrong JSON type (a malformed payload, which the router answers with its error reply). Like `routeKey`, they look below a subcommand, so `/reminder set`'s options are found the same way.

The solve commands share two options from `options.go`: `puzzle`, optional, with the 14 puzzles as choices (label `Name()`, value `Key()`, as the Python bot's `PUZZLE_CHOICES`), read as 3x3 when left out; and `timeid`, a required **integer** (Python's was a string), so Discord itself rejects anything that isn't a number.

### Deferral

A handler that may take longer than 3 s calls `endpoints.Defer(ctx)` before the slow part. The first call sends the deferral callback; later calls do nothing. When the handler returns, the router sends its reply's `MessageRequest` as an edit, `PATCH /webhooks/{app}/{token}/messages/@original`, within the token's 15 minutes. The handler signature doesn't change, and a handler that never calls `Defer` is answered with its own callback.

- **A command, or a modal submit,** gets type 5 (`DEFERRED_CHANNEL_MESSAGE_WITH_SOURCE`), which shows "*bot* is thinking…", and the edit replaces it.
- **A component** gets type 6 (`DEFERRED_UPDATE_MESSAGE`): "ACK an interaction and edit the original message later; the user does not see a loading state". The edit then changes the message the component is on. The Python bot's `AlgorithmsView.select_callback` relies on exactly this (`defer()`, then `edit_original_response`), in production. A bare type-6 reply after a component's deferral sends nothing more.
- **A modal can't follow a deferral** (Discord shows a modal only as the first answer). The router logs `a modal can't follow a deferral` and edits in `CommandFailed`.

- **The handler decides when, not the route.** A deferral fixes the reply's visibility. Discord: after a deferral, a follow-up "will function as Edit Original Interaction Response", and "the ephemeral flag will be ignored, and the value you provided in the initial defer response will be preserved." So everything after a public deferral is public. A handler refuses ephemerally **before** it defers: `/sessions` checks the per-puzzle cap (`puzzle.CheckSessions`), then defers, then calls the Scrambler. `/leaderboard` checks that it is in a server, then defers, then reads the member list. A per-route deferral, the earlier plan, would have made that refusal public, against the 2026-12-12 rule.
- **After `Defer`, every reply is public**, the router's `CommandFailed` included. A handler's ephemeral reply after it is sent without the flag, with a Warn log.
- **After `endpoints.DeferPrivate(ctx)`, every reply is private.** It is for a command whose refusals only come after the slow part, such as moves only the Scrambler can check. It sends a type 5 whose data is only `"flags": 64`; Discord: for a type 5, "the only valid message flag you may use is `EPHEMERAL`". Only the user sees the "thinking…", the reply and the router's `CommandFailed`, flagged or not, so nothing is logged as shown to everyone. The edit never carries the flag: the deferral has decided. The first deferral wins, so `DeferPrivate` after `Defer` changes nothing. A `FollowUp` is its own message, public unless it is flagged. Only commands use it: on a component it would answer with a new private message, not an edit of the component's.
- **`/check` defers privately.** `/check puzzle scramble solution` takes every puzzle, a scramble of at most 1,000 characters and a solution of at most 5,000 (`max_length`, the API's own limits). It answers "Solved" (green) or "Not Solved" (red) with the scramble. The solution isn't repeated: it can be longer than an embed's 4,096-character description. Moves the Scrambler refuses are answered with its reason, which names the move, and nothing is logged. The API repeats at most 20 characters of that move, so the reason always fits in a message. An outage gets `CheckFailed` and is logged.
- **If the deferral itself fails**, `Defer` returns the error and the router sends nothing more: the token is most likely spent.
- **Outside the router** (a handler's unit test) `Defer` does nothing and returns nil. `command/mock_test.go`'s `route` runs a command through a real router when a test needs the order of the calls.
- **Files.** A reply's `MessageRequest.Files` are uploaded as `multipart/form-data`: `payload_json`, then `files[n]`. The client fills `attachments` (`id` = n, `filename`), and an embed shows a file with `attachment://<name>`. This works on the type-4 and type-7 callbacks, the edit and a follow-up. On an edit, `attachments` is the list of files to keep: Discord's webhook page says "Any provided files will be **appended** to the message. To remove or replace files you will have to supply the `attachments` field which specifies the files to retain", and "Starting with API v10, the `attachments` array must contain all attachments that should be present after edit, including **retained and new** attachments". So an edit with new files replaces the old ones (the client lists only the new, `withAttachments`, even over an empty list the caller set), and an edit without files and without `attachments` keeps them. To **remove** every file, an edit sends `"attachments": []`: set `MessageRequest.Attachments` to an empty, non-nil slice. The field is `omitzero`, as `Components` is, so nil sends nothing and leaves the files; with `omitempty` the empty list would be dropped too, and the old file would stay. Two users: `/oll` and `/pll` (`algorithmUpdate`, for a page with no picture; seen live on 2026-12-18), and `/train` when a Next fails.

### Route keys

`routeKey` joins the command name with its subcommand group and subcommand, if it has them: `help`, `reminder set`, `a b c`. A subcommand is always the only option at its level, so the walk follows single `SUB_COMMAND_GROUP` (2) or `SUB_COMMAND` (1) options. Ordinary option values are never part of the key.

A `Command` with subcommands sets `Subcommands` (handlers by subcommand name) instead of `Handler`: Discord never sends such a command on its own. `Command.Routes()` yields `"name"` for `Handler` and `"name sub"` for each subcommand, in name order, and `cmd/main.go` registers each.

## Components and modals

Built in phase 5, step 5.1. A button click or a select choice arrives as type 3 (`MESSAGE_COMPONENT`), a submitted form as type 5 (`MODAL_SUBMIT`). Both carry the `custom_id` the bot gave the component or the modal, and the router dispatches on it.

- **Patterns.** `router.Component("timer/{id}/stop", h)`. A pattern's parts, between slashes, are literal or a name in braces. `{id}` matches one non-empty part without a slash. A last part written `{tz...}` matches the rest of the ID, slashes included, for values such as time zones (`reminder/time/{tz...}` matches `reminder/time/America/New_York`). The handler reads the parts with `endpoints.PathValue(ctx, "id")`, as `http.Request.PathValue` does. When several patterns match, the first registered wins. A `custom_id` is at most 100 characters, and no two components of one message may share one.
- **The state of a component can live in its `custom_id`.** A route that needs nothing else (algorithm paging, the reminder flow) keeps no server-side state, so its buttons survive a restart. Only the timer keeps a session (`app/endpoints/session`, built in step 5.2; see `timer.md`), so its buttons answer "This timer is no longer active." after a restart.
- **No route** (a button from an older version, or one whose state is gone) gets the ephemeral `embed.UnknownComponent`, "This button is no longer active.", instead of Discord's "This interaction failed".
- **What arrives:** `in.Component` holds `CustomID`, `Type` (the component used; 0 for a modal submit), `Values` (a select's choices) and `Inputs` (a modal's text inputs by their `custom_id`). `DecodeInteraction` reads `data` by the interaction's type, because the two shapes clash on `id`: a command's is a snowflake string, a component's an integer (Discord's button example: `"id": 2`). One struct read with `json:"id,string"` failed on every such click, and the router dropped it; found in the 2026-12-13 review of step 5.1, before anything sent a button. `in.User` is the person who clicked, not the one who used the command: a handler that belongs to one user checks it.
- **What is sent:** `MessageRequest.Components` holds up to 5 `ActionRowRequest`s, each with up to 5 `ButtonRequest`s or one `StringSelectRequest` (at most 25 options). On an edit, **nil leaves the message's components as they are**, and an **empty, non-nil slice removes them** (the field is `omitzero`, so only the second sends `"components": []`). Each component type writes its own `type` in `MarshalJSON`, so a caller never sets it.
- **Modals.** A reply of type 9 carries a `ModalRequest`: a `custom_id`, a title of at most 45 characters, and 1–5 `LabelRequest`s, each holding a `TextInputRequest`. Discord: "Action Row with Text Inputs in modals are now deprecated" and "all Text Inputs should be placed inside a Label component", so the bot sends Labels. `DecodeInteraction` reads the submitted values from Labels and, in case Discord sends the older layout, from action rows.
- **Not in the docs, confirmed live on 2026-12-13** (the timer's live check): an edit leaves the fields it doesn't send as they are (the timeout edit sends only `content` and `components`, and the "Timer Started!" embed and the `/scramble` picture stayed), and `"components": []` removes the buttons (after Confirm and Delete). Discord's webhook page only says "All parameters to this endpoint are optional and nullable". The attachment rules (see Deferral) are in the docs.

### Follow-ups

`endpoints.FollowUp(ctx, msg)` asks the router to send another message once the reply has gone out: `POST /webhooks/{app}/{token}` (`Service.SendFollowup`). It is for something shown under a reply. Its first user is `/daily`'s offer of a reminder (step 5.4, see "The daily challenge"), which sets `MessageFlagEphemeral` on the follow-up itself.

- **Sent after the reply**, deferred or not, in the order the handler asked. Discord: after a type-5 deferral, a follow-up sent first would "function as Edit Original Interaction Response"; the router edits first, so a follow-up is always a new message.
- **It can be ephemeral when the reply is public**, since it is its own message ("You can use the EPHEMERAL message flag `1 << 6` (64) to send a message that only the user can see").
- **Only after success:** nothing is sent if the handler returned an error (even with its own reply) or if the reply failed. A failed follow-up logs `endpoints: send follow-up` and the interaction still counts as handled.
- Outside the router (a handler's unit test) `FollowUp` does nothing: test a follow-up through `route` with `recordingResponder`, which records `"followup"` calls.

### The reminder flow (`/reminder`)

Built in phase 5, step 5.3: the first command with `Subcommands`, and the first select → modal flow. It only **stores** a reminder; phase 6's job sends the DMs.

| Step | `custom_id` | Answer |
|---|---|---|
| `/reminder set`, or the "⏰ Remind me daily" button | `reminder/start` (the button, which `/daily` sends to a user who has never set a reminder) | `component.TimezonePicker()`: an ephemeral type 4, "Pick your timezone:" and the menu |
| A choice in the menu | `reminder/tz` | A listed zone: the form `reminder/time/{tz...}`, the zone in its ID, asking for the time. "Other": the form `reminder/custom`, asking for the time and the zone. A value the menu doesn't list is an error. |
| The form sent | `reminder/time/{tz...}`, `reminder/custom` | `SetReminder`, then an ephemeral type 4: "Reminder set for **09:00** in **Europe/London**. …", "Invalid time. …", or "Unknown IANA timezone `…`. …" (the zone trimmed); a failed save "Couldn't save your reminder. …", returned with the error |
| `/reminder show` / `disable` | — | An ephemeral type 4, no deferral: the settings ("**Daily reminder**", Time, Timezone, Status **On**/**Off**) or "No reminder set. …"; "now off" or "You don't have a reminder set yet. …"; a failure "Couldn't fetch/disable your reminder. …" with the error |

- **No state between the menu and the form.** A listed zone travels in the form's `custom_id`, so the routes keep nothing in memory: the menu keeps working after a restart and never expires. Python's view stopped answering after 5 minutes. The longest listed form ID is 33 characters, within 100 (`TestPresetZones`).
- **The menu lists 24 zones and "Other"**: 25, Discord's most (`presetZones`, Python's list and labels). Each listed zone is checked against the zone database in `TestPresetZones`, so a typo can't reach a user.
- **The forms are Python's**: titled "Daily Reminder", the time input "Time (24h, HH:MM)" (placeholder `09:00`, 4–5 characters, so `9:00` gets through to be refused with its own line), the zone input "IANA Timezone" (placeholder `America/New_York`, at most 64). Each input sits in a Label.
- **No owner check**: the menu and the forms are on ephemeral messages only their user sees, and the button opens a menu for whoever clicks it.
- **After "Invalid time"** the user picks from the menu again: Discord doesn't allow a modal in answer to a modal submit ("Not available for `MODAL_SUBMIT` and `PING` interactions").
- **Known limit, kept as in Python (decided 2026-12-16):** the menu still shows the zone chosen last, and **Discord's app sends nothing when that same zone is chosen again**. Seen live: after a refused Europe/London form, choosing Europe/London again reached no route; choosing another zone and then Europe/London opened the form. The workaround is that, or a new `/reminder set`. The fix considered and not taken: answer each form with a type 7 that updates the menu message (a refusal above a fresh menu, a success replacing it), which Discord allows for a modal opened from a component.
- **The validator is the domain's** (`reminder.ParseSchedule`, time first, then zone). `SetReminder` calls it before its transaction, so a refused form writes nothing, not even a user row.
- `/reminder` is logged as `reminder_set`, `reminder_show` or `reminder_disable` (the route key with `_`); the menu and the forms aren't logged, as components never are.

## The daily challenge (`/daily`)

Built in phase 5, step 5.4. `/daily` shows today's daily challenge: the UTC day's scramble, its picture, and a timer whose Confirm enters the solve (`timer.md`). `usecase.StartDaily` does the reading (`usecase.md`); `command/daily.go` answers.

| Case | Reply: every one an ephemeral type 4, none deferred |
|---|---|
| Already entered today | "You already did your daily, your time is 14.34s (+2). Come back tomorrow please ☺️" (`embed.DailyAlreadyDone`, the time as `/time` shows it: `12.34s`, `14.34s (+2)`, `12.34s (DNF)`) |
| No scramble for today | "Daily scramble not generated yet. Come back later." (`usecase.ErrNoDailyScramble`) |
| Otherwise | `StopwatchPrompt`, the embed "Your 3x3 Scramble" showing `attachment://daily_rubiks_cube.png`, the prepared picture, and the buttons of a timer whose `DailyDate` is today; then, for a user who has never set a reminder, the offer as a follow-up |
| A read or the picture fails | The router's ephemeral `CommandFailed`, with no timer and no follow-up |

- **No deferral, because a deferral is public.** `Defer` sends a plain type 5, and Discord keeps a deferral's visibility for everything after it, so a deferred `/daily` would show the timer to the channel. `DeferPrivate` came later, and `/daily` doesn't need it: it only reads the database and prepares a small picture: 0.28–1.07 s live, well inside the 3 s. Python deferred with `ephemeral=True`.
- **"Today" is read once**, from the `Clock` (`challenge.DateFor`), and the timer carries that date (`DailyDate`), so a `/daily` started at 23:58 UTC and confirmed after midnight counts for the scramble it showed.
- **The reminder offer**, "Want a daily reminder? Click below to set a time and timezone." with `component.RemindMeButton()`, goes **only to a user who has never set a reminder**: no user row, or no `daily_reminders` row, whether on or off (`StartDailyResult.OfferReminder`). The owner chose this on 2026-12-17: a daily player would otherwise see it every day, and a user who turned the reminder off has already said no. Python sent it after every `/daily`. The follow-up sets `MessageFlagEphemeral` itself, since a follow-up's visibility is its own and the timer above it is private.
- **The picture is prepared before the timer is made**, so a picture that fails leaves no timer behind. `TestDailyFails` checks it (with the two steps swapped, it failed: one timer left).
- **No user row is written.** `StartDaily` only calls `GetUser`, as Python's `get_db_user_id` only read. The row comes with the first Confirm, from `RecordSolve`'s `EnsureUser`.
- **Two daily timers at once** (two `/daily` before either Confirm): the second Confirm answers "Solve Not Saved" / "You already did today's daily." and writes nothing, its solve included (`timer.md`). Python stored both.
- **Compared with the Python bot** (`daily_commands.py:27–114`). Kept: every reply private, the content line, the title "Your 3x3 Scramble", azure, the file name `daily_rubiks_cube.png`, the offer's text and button, and the description "Start your daily scramble section" (its typo, like `/help`'s "daily section", is an open item). Changed: no deferral (above); "already did" shows the time as `/time` does, where Python printed the column and the status (`12.34 (Completed)`); "tommorrow" and "latter" fixed; the offer only to users who never set a reminder; Python's "Error getting your User profile" and "Error getting daily scramble" become the router's `CommandFailed`.
- **What it gives up, as in Python:** an attempt counts only at Confirm. A user can Cancel before Stop, or leave a stopped daily to time out, then run `/daily` again for a new try. Closing that would mean storing the attempt at Stop.

## The solver (`/solve`)

`/solve puzzle scramble` answers with a solution from the Scrambler (scrambler.md, "The API"). `puzzle` offers the four with `HasSolver()`: 2x2, 3x3, pyraminx and skewb. `scramble` is text of at most 1,000 characters, the API's limit (`maxScrambleLength`), which Discord enforces through `max_length`.

| Case | Reply: every one private, in the edit after `DeferPrivate` |
|---|---|
| Solved | "Your 3x3 Solution": the scramble, the solution and its number of moves, with the footer "Found by a computer, not a human method." |
| Nothing to solve (`R R'`) | The same embed with "This scramble leaves the puzzle already solved." |
| Moves the API refuses | Its `detail`, such as "Not a valid 3x3x3 Cube scramble: move 3, Q, is unknown or can't be done there". A refusal, so it isn't logged as an error. |
| The Scrambler down | `embed.SolutionFailed`, and the error is logged. |

- **Private, because only the API can spot a typo**, and it answers after the deferral. A public deferral would show the refusal to the channel, against the 2026-12-12 rule.
- **The embed shows the scramble as it was solved**, after `puzzle.CleanMoves`: a phone's `U’` is shown, and sent, as `U'`.
- **The scramble is in the description, not a field.** Discord refuses a field with a blank value, which a blank scramble would give.
- **Today's daily scramble isn't refused** (the owner's choice): any solver online gives the same answer.

## The algorithm guides (`/oll`, `/pll`)

Built in phase 5, step 5.5. `/oll` and `/pll` page through the OLL and PLL algorithms one case at a time, with a picture of each case. Everything they show is in memory, so they answer at once with a **public type 4 and never defer**. `command/algorithm.go` builds both commands from one function; `component/algorithm.go` has the view and its two routes.

| Step | `custom_id` | Answer |
|---|---|---|
| `/oll` or `/pll` with no `arg` | — | The red embed "No algorithms selected" / "Please select a group from the menu.", the group menu, and Back and Next both disabled |
| `/oll arg:<group>` | — (each choice's value is the group's slug) | Page 1 of that group |
| A choice in the menu | `alg/{set}/{owner}` | Page 1 of the chosen group, as a type 7 |
| Back or Next | `alg/{set}/{owner}/{group}/{page}/{back\|next}` | The page before or after, as a type 7 |

- **A page** is the embed "OLL Algorithms: Cross", yellow (`0xfee75c`) for OLL and green for PLL, one field "OLL 21" holding the moves, the footer "Algorithm 1/7", and the case's picture uploaded as `21.png` and shown with `attachment://21.png`. Below it, the menu (placeholder "Choose a group...") on the first row, and grey Back and Next on the second, each disabled where it can't go.
- **All the state is in the `custom_id`**: the set, the owner's user ID, the group's slug, and the page the button sits on. The routes keep nothing in memory, so a message keeps working after a restart and never expires. `TestAlgorithmCustomIDs` builds every page of every group with the largest possible user ID and checks each ID is at most 100 characters and that no two components of a message share one.
- **Only the owner's clicks count.** Anyone else gets the ephemeral "This view is not for you.", and the message doesn't change. An ID that doesn't parse, or names a group that doesn't exist, gets `UnknownComponent`, and so does one for F2L, which has no guide.
- **A click from a page the message has already left** (a fast second Next on the page before the last) asks for a page out of range, and gets a bare type 6 that changes nothing.
- **The picture on a page change.** A type 7 carrying the new picture replaces the old one (the client lists only the new file in `attachments`). A page with no picture sends `"attachments": []` (`algorithmUpdate`), or the previous page's picture would stay under the new text (see Deferral, "Files").
- **The groups**: 15 for OLL and 3 for PLL, sorted by name as Python's menu was, holding 57 + 21 = 78 cases (`groupCases` in `catalog.go`; the moves in `algorithms.json`, compiled in with `//go:embed`). OLL's **Square Shape** (5, 6) and **Knight Move Shape** (13–16) are additions (Build Plan 12.10): Python's 13 groups left those six cases unreachable. `TestEveryCaseInOneGroup` checks that each case is in exactly one group, with `algorithms.json`'s moves.
- **`arg`'s choices** are the groups. Discord sends only registered choices, so an unknown slug can only come from an older registration, and it is an error (the router's ephemeral `CommandFailed`).
- `/oll` and `/pll` are logged as `oll` and `pll`; the menu and the buttons aren't logged, as components never are.

### The picture preload

At boot, before the commands are registered, `algorithmImages` in `cmd/main.go` reads every picture through `catalog.Preload`: 8 at a time (`preloadConcurrency`), with 15 s for all of them together (`PreloadTimeout`). The keys are `oll/{id}.png` and `pll/{id}.png`, the names the Python bot's Blob container used. After that the pictures are only read (`catalog.Images`), and no interaction touches S3. **A picture is never a reason not to start:**

| `s3:` section of the config | Result | Log |
|---|---|---|
| Every key empty | Text only | Info `algorithm pictures off: no s3 section` |
| Only partly filled in | **The bot doesn't start**: a typo would otherwise turn the pictures off without a word (`S3Config.Enabled`) | `config: s3.<key> is required when the s3 section is set` |
| Filled in, with an `endpoint` that isn't an http(s) URL with only a host (such as `r2.example.com` without `https://`) | **The bot doesn't start** (`storage.NewClient`) | `config: s3: storage: endpoint "…" isn't an http(s) URL with only a host` |
| Filled in, and S3 fails some or all | Text only for each picture that failed | Warn `algorithm pictures loaded loaded=… missing=[…] err=…`, with every missing key and the first error |
| Filled in, and all load | Pictures | Info `algorithm pictures loaded loaded=78 missing=[] took=…` |

- **The client** (`app/storage`) is one GET signed with AWS Signature Version 4 (`app/platform/sigv4`, on the standard library): the AWS SDK would add about 15 modules for one signed request. `TestSignGetVanilla` checks the signing against the `get-vanilla` case of AWS's own SigV4 test suite. An empty `endpoint` means AWS, addressed as `https://{bucket}.s3.{region}.amazonaws.com/{key}`; with one set, path-style `{endpoint}/{bucket}/{key}` for S3-compatible storage. An object over 5 MiB is refused. An error names the key, the status and S3's `<Code>`, never the secret or the signature. S3's `<Message>` isn't kept.
- **The key needs only `s3:GetObject`, granted on the objects.** The policy's resource must be `arn:aws:s3:::<bucket>/*`. A policy naming only the bucket, `arn:aws:s3:::<bucket>`, matches no object, so every GET is `403 AccessDenied`. Without `s3:ListBucket`, S3 also answers 403, not 404, for an object that doesn't exist, so a 403 means either "not allowed" or "not there"; granting `ListBucket` on the bucket's ARN would turn a missing file into `404 NoSuchKey`. A signing problem looks different: `SignatureDoesNotMatch` (the secret), `InvalidAccessKeyId` (the key), or a redirect or `AuthorizationHeaderMalformed` (the region).
- **Measured on 2026-12-18:** 78 pictures in 1.33–1.42 s from the dev machine; with no `s3:` section, startup skips it entirely.

**Compared with the Python bot** (`cogs/algorithm_commands.py`, `views/algorithms.py`):
- **Kept:** the embed's title, colours, field and footer; "No algorithms selected"; the placeholder "Choose a group..."; "This view is not for you."; grey Back and Next; `attachments=[]` for a page with no picture; the groups sorted by name.
- **Changed:** Python deferred publicly and sent the view as a follow-up, and downloaded a group's pictures from Azure Blob when the group was opened (its menu deferred "to allow time for image downloading"). Here every picture is in memory from boot, so nothing defers. Python's view stopped answering after 180 s idle, and later clicks showed "This interaction failed"; here the state is in the `custom_id`. Two OLL groups added. `/oll`'s `arg` now has the description `/pll`'s had ("Optional: Jump to a specific group"); Python's `/oll` gave none. Python's "Unknown OLL group: …" reply is gone (above).

**What it gives up:** a picture changed in S3 shows only after a restart, and a preload that failed isn't retried, so the bot stays text-only until it restarts. The 78 pictures stay in memory for the life of the process.

## The trainer (`/train`)

`/train set:<PLL|OLL|F2L> case:<optional>` shows a 3x3 scramble that leads to a case, with its picture, to practice recognizing and solving it. There is no timer. `command/train.go` has the command; `component/train.go` the message (`TrainView`, which the command and Next share) and the two routes.

| Step | `custom_id` | Answer |
|---|---|---|
| `/train` with a case the set doesn't have | — | Private, before the deferral: "OLL has cases 1 to 57.", or PLL's list |
| `/train` | — | Public, after a type 5: "Your PLL Scramble", its picture, and both buttons. A chosen case is named ("Your PLL T Scramble"); a random one isn't, so that it can be recognized. |
| **Show algorithm**, by anyone | `train/show/{set}/{case}` | A private type 4 with the case, its moves, its picture for OLL and PLL (`catalog.Images`), and "You may need to turn U first." |
| **Next**, by the owner | `train/next/{set}/{owner}/{case\|random}` | A type 6, then the message edited to another scramble of the same choice. Anyone else gets the private `embed.TrainNotYours`. |

- **`case` is free text**: OLL (57) and F2L (41) have more cases than the 25 choices Discord allows. `catalog.FindCase` ignores upper and lower case, and the handler trims spaces.
- **All the state is in the `custom_id`**, as in `/oll`, so the buttons work after a restart and never expire. The case of the scramble shown is in Show algorithm's ID, where a client doesn't display it, and the picture's file name doesn't give it away.
- **When the Scrambler fails**, the red embed `TrainFailed` replaces the scramble, and only Next stays, to try again. This holds for the command as for Next. The text is in the embed and not in `Content`, because `Content` is `omitempty`: the next edit couldn't clear it. `Attachments: []` removes the old picture. The error is returned with the message, so it is logged. An answer for a case the catalog doesn't have counts as a failure too, since Show algorithm would have nothing to show.
- **Known limit, kept (decided 2026-12-26):** two presses of Next at once both run, and the one that finishes last wins, so a slow first press can replace the newer scramble. Next again brings another.
- **F2L** is in `catalog.TrainerSets` but not in `Sets`: it has no groups, no pictures and no guide. Its 41 algorithms are copied from the API's repository (`AlgorithmSet.kt`), with `Rw` written `r`. The numbers are SpeedCubeDB's, as the API's are; some lists count the solved pair as 37, which makes these 37 to 41 their 38 to 42.
- `/train` is logged as `train`.

### Work after the reply

`endpoints.AfterReply(ctx, fn)` asks the router to run `fn` once the reply and its follow-ups have gone out, on the same goroutine, for work the reply mustn't wait for. Its one user is the level role check (`level-roles.md`).

- **It runs even if the reply couldn't be sent**, since what the handler did is done. It doesn't run if the handler returned an error.
- **Shutdown waits for it**, as for any handler, and doesn't cancel its context, so `fn` must end by itself within the 20 s grace.
- `interaction handled` is logged before it, so `took` stays the time of the reply.
- Outside the router (a handler's unit test) it does nothing.

## Levels (sub-30, sub-20)

A user's 3x3 level comes from their best Ao12 (`domain.md`, `level`). The bot's messages show it in three places, and a server can also turn on a role for each level (`level-roles.md`):

- **`/personal_bests`**, for the 3x3 only: a "Level" field, such as `**Sub-25** · 1.33s to go to sub-20`. Without an Ao12 it says how to get one.
- **The timer**, when a solve reaches a new level (`timer.md`).
- **`/leaderboard`**, after the name: `1. amy · Sub-20 · **11.00s**`. Each member has one line in the embed's description. Members with equal results share a place, 1, 1, 3 (`challenge.Places`), and are listed by username. The line is sent as `1\. amy`: users report that Discord numbers a Markdown list itself, whatever numbers were typed (no official page says so), which would turn 1, 1, 3 into 1, 2, 3. Until this change names and times were two inline fields, which line up only while no line wraps: with a level added, a long name could wrap and leave every time below it next to the wrong member. If any line shown has a level, a footer says where levels come from. The description holds 4,096 characters, roughly 110 members, and then "…and N more".

**Checked live on the test bot on 2027-01-01**, everything as expected, with no warning or error: no level without an Ao12, a first level, the next one, and back down after `/delete_time`; no Level field for 3x3 one-handed; and two tied members both on "1.", with no backslash shown. What Discord does without the backslash wasn't tried. Only the unit tests cover the place after a tie (1, 1, 3), the 4,096-character limit and the wording in `/help`.

## Server members (`/leaderboard`)

There is no membership table for `/leaderboard`. The one table that says which servers a user is in, `level_role_members`, holds only what the level role check needs (the servers with level roles on, `level-roles.md`), and `/level_roles off` deletes a server's rows; don't use it here. `/leaderboard` asks Discord for the server's members when it runs, and the `Leaderboard` query matches their IDs against `users.discord_id` as one array parameter.

- **`Service.GuildMemberIDs`** pages `GET /guilds/{guild}/members` with `limit=1000`. Each page starts `after` the **highest** user ID of the page before (Discord: "the highest user id in the previous page"), and the first page shorter than 1,000 ends it. A member without `user` (optional in the docs) is skipped. A full page that doesn't raise `after` is an error rather than an endless loop.
- **It needs the Server Members intent enabled on the application**, which production has approved. Without it Discord refuses the call (most likely a 403; not yet seen live), and the user sees the public `CommandFailed`. The gateway still identifies with `GUILDS` only: no member events, no privileged intent in Identify.
- **`Service.GuildName`** reads the title's server name from `GET /guilds/{guild}`, which needs no intent. Discord's docs don't list which fields the interaction's partial `guild` carries, so the name isn't taken from there.
- **`MemberCache`** keeps each guild's `{Name, MemberIDs}` for `memberCacheTTL`, 5 minutes (`cmd/main.go`). A per-guild lock makes callers who ask for one guild at once wait for a single fetch. A failed fetch isn't kept. Each entry counts the calls using it (`callers`, under the map lock). When a guild not in the map is asked for, the cache first sweeps out every entry that no call is using and that isn't live (expired, or never filled), so an entry being fetched, first time or refresh, is never swept, and the sweep never waits on a fetch. An expired entry stays until such a sweep, and is fetched again before it is used. **Cost:** a member who joined less than 5 minutes ago is missing until the entry expires. Python's gateway member cache was live.
- **Shutdown.** Handlers run on a context that shutdown doesn't cancel, so a cold fetch of a big server could outlast `ShutdownGrace` and leave a public "thinking…" unanswered. `MemberCache.Stop()` cuts every fetch in flight short and refuses later ones (an already cached guild is still returned), each with an error wrapping `ErrMemberCacheStopped`, so the router still edits in `CommandFailed`. `cmd/main.go` calls it with `scrambler.Client.Stop`, 15 s after SIGTERM (`callCutoff`). It isn't on `discord.Service`, because the router needs the service at that point to send the edit. Both fixes in this section came from the 2026-12-13 review.
- **Replies compared with the Python bot** (`daily_commands.py:116–217`). Kept: the public deferral, the title "<server>'s Daily Leaderboard", the description, blue, the time strings (`14.34s (+2)`, `12.00s (DNF)`), the order (finished by effective time, then DNFs), and "No daily solves found for today.". Merged: Python's "No users in this server have registered with the bot." becomes the same "No daily solves found…", since one query returns only entries. Dropped: "No members found in this server.", which can't happen (the caller is a member). New: `GuildOnly` in a DM, where Python crashed after deferring; one line per member instead of the inline Name and Time fields ("Levels", above), up to the description's 4,096 characters, where Python would send an oversized embed and fail; and the command is counted in `command_log` (defect 12.4).
- **Cost of a cold cache:** one call for the name, then one per full 1,000 members and one more, since paging only stops on a short (possibly empty) page: ⌊N/1000⌋ + 2 calls, one after another, each through `Client.Do`'s 429 retry and the 15 s HTTP timeout. A 50,000-member server is 52 calls (50 full pages, an empty one, and the name). If that proves slow, Build Plan 14.5 has the fallback: gateway op 8 with the day's entrants as `user_ids`.

## Command log middleware

`LogCommands(cl, logger)` calls `LogCommand(ctx, name)` for every type-2 interaction, using the route key with `_` for each space: `/help` is `help`, and `/reminder set` is `reminder_set`. Those are the names the Python bot logs (`reminder_set`, `reminder_show`, `reminder_disable`), so production's `command_log` and monthly `command_track` counts carry on after the data copy. (Until phase 5 it logged the top-level name, `reminder`.) Components and modal submits aren't logged, as in Python. `LogCommand` writes `command_log` and bumps the month's `command_track` row in one statement (see the postgres adapter).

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
- **One bot per application.** A second copy on the same token would answer every interaction twice, and its start would overwrite the first one's commands. Test with a separate test application.
- **Limits from the docs:** 100 global slash commands, 25 options per command, and "200 application command creates per day, per guild".

`command.All` is the single list for both registration and routing, so a registered command can't be missing a handler. `TestAllDefinitionsAreValid` checks each definition against Discord's rules: a lowercase name matching `^[-_\p{L}\p{N}]{1,32}$`, a description of 1–100 characters, type 1, and either a handler or, for a command with subcommand options, one handler per subcommand and no other.

## Adding a command

1. Create `app/endpoints/command/<name>.go` with a function that returns a `Command{Definition, Handler}`. Look up the description in the Python bot's decorator.
2. Put its text in `app/endpoints/embed/<name>.go`.
3. Add it to `All`. If it needs something from the rest of the bot (a use case, the app ID), add a field to `Deps`, and fill it in `cmd/main.go`.
4. Add `<name>_test.go`. Run the handler (`runEmbedCommand` in `command_test.go` does it for a one-embed reply) and check the reply.
5. If it has subcommands, define them as `OptionSubCommand` options and set `Subcommands` (a handler per subcommand name) instead of `Handler`. `Routes()` gives the router `"reminder set"`, `"reminder show"`, ….
6. If it sends buttons, a select or a modal, put them in `app/endpoints/component/<name>.go`: the builder of each component (with its `custom_id`) next to the route whose pattern reads it, returned from `All`. `cmd/main.go` registers every route `component.All` returns.

## REST and errors

- **The callback and the edit aren't bound by the global rate limit.** Like every call, they go through `Client.Do`, so a 429 is waited out and retried up to 3 times, unless the wait would outlast the request's deadline: then the 429 comes back at once. Both bodies from `newMessageRequest`, JSON or multipart, are a `bytes.Reader`, so they can be sent again in full, files included.
- **The interaction token never reaches a log.** Errors name the route with placeholders (`POST /interactions/{id}/{token}/callback`, `PATCH /webhooks/{app}/{token}/messages/@original`, `POST /webhooks/{app}/{token}`) instead of the real path. `requestError` also unwraps `*url.Error`, which would otherwise repeat the full URL.
- **The HTTP client times out after 15 s** (`cmd/main.go`).

## Logs

At Info: the picture preload's line just before it (`algorithm pictures loaded …`, at Warn when a picture failed, or `algorithm pictures off: no s3 section`; see "The picture preload"), `commands registered` once at boot (`scope=guild guild=… count=…` or `scope=global count=…`), then `endpoints: interaction handled` for every interaction, with `command` (or `component`, the `custom_id`), `user`, `guild`, `interaction`, `took` and `deferred`.

At Warn and Error:

- `endpoints: unknown command` (Warn): a registered command with no route, for example one left over from an older registration.
- `endpoints: unknown component` (Warn): a `custom_id` no pattern matches, such as a button sent by an older version.
- `endpoints: command failed` / `endpoints: component failed` (Error): a handler error or panic. The panic's stack is in `err`. `replied=true` when the handler's own reply was sent (such as the Scrambler being down).
- `endpoints: defer interaction` (Error): the type-5 or type-6 callback failed, so nothing more is sent.
- `endpoints: a modal can't follow a deferral` (Error): a handler deferred and then returned a modal; the user gets `CommandFailed`.
- `endpoints: send follow-up` (Error): a follow-up failed; the reply had already gone out.
- `endpoints: ephemeral reply after a deferral is shown to everyone` (Warn): a handler returned an ephemeral reply after `Defer`; refuse before deferring instead.
- `endpoints: answer interaction` (Error): the callback or the edit failed (`deferred` says which). The user sees "This interaction failed", or "thinking…" that never ends.
- `endpoints: dropping interaction` (Error): the event couldn't be decoded or had no ID or token.
- `endpoints: dropping guild join` (Error): a joined `GUILD_CREATE` that `DecodeGuildCreate` refused, so no welcome.
- `endpoints: unhandled interaction type` (Warn): an interaction type the router doesn't answer, such as autocomplete (4), which no command uses.
- `endpoints: log command` (Warn): a command-log write failed.

## Testing

```sh
go test ./app/endpoints/... ./app/adapter/discord/ ./app/platform/... ./app/catalog/ ./app/storage/
```

| File | Covers |
|---|---|
| `endpoints/router_test.go` | Routing by name and by subcommand; `routeKey`; other events, bad payloads and autocomplete get no reply; an unknown command, an error, a panic and a nil reply each get an ephemeral error; middleware order; a duplicate route panics. Deferral: type 5 at the moment `Defer` is called, then an edit through the application's webhook; a second `Defer` sends nothing; an error, a nil reply, a reply without a message and a panic after `Defer` each edit in a public `CommandFailed`; an ephemeral reply after `Defer` loses its flag; `DeferPrivate` sends the flag, and a reply, an ephemeral one and an error after it are each a plain edit with no warning; `DeferPrivate` after `Defer` changes nothing; a failed deferral sends nothing more; `Defer` and `DeferPrivate` outside the router are no-ops; no `Defer`, no edit. An error with a reply sends that reply, deferred or not. Components: routed by pattern, with `PathValue` (a `{tz...}` with slashes too); the first matching pattern wins; an unknown `custom_id` gets an ephemeral `UnknownComponent`; a malformed or duplicate pattern panics; a component's deferral is type 6 and a modal submit's type 5, each then an edit; a bare type 6 is sent once, deferred or not; a modal goes out as type 9, and after a deferral becomes a `CommandFailed` edit. Follow-ups: sent after the callback or after the edit, in order, through the application's webhook; none after a handler error or a failed reply; `FollowUp` and `PathValue` outside the router do nothing. `OnGuildJoin`: a joined `GUILD_CREATE` reaches it decoded, with a deadline; one not joined, or undecodable, doesn't. |
| `endpoints/pattern_test.go` | `parsePattern` refuses empty parts, stray or unclosed braces, empty and repeated names, and a `{name...}` not last. `match`: literal and named parts, a part too many or too few, an empty named part, and `{tz...}` taking slashes but not nothing. |
| `endpoints/middleware_test.go` | `reminder set` is logged as `reminder_set`; a failed write still replies; the write's context outlives the interaction's; component clicks aren't logged. |
| `endpoints/mock_test.go` | Helpers only: `fakeResponder` (callbacks, edits, follow-ups, and their `order`), `fakeCommandLogger`, `commandEvent` / `componentEvent` / `interactionEvent` (an `INTERACTION_CREATE` in a guild), `contentReply`, `discardLogger`. |
| `command/sessions_test.go` | `puzzle` required with the six cubes, `count` a required integer 1–10; the scrambles joined by blank lines after a deferral; too many scrambles refused ephemerally **with no deferral** and no use case call; the Scrambler down; too long for a message fails; other errors. |
| `command/solve_test.go`, `embed/solution_test.go` | `puzzle` required with the four that have a solver, `scramble` a required string of at most 1,000 characters; a private deferral, then the embed with the scramble as it was solved; refused moves show the API's reason, the Scrambler down `SolutionFailed`, any other error `CommandFailed`, all private. The embed: the number of moves, one move, already solved. |
| `command/scramble_test.go` | `puzzle` required with 14 choices; after a deferral, the azure embed "Your PYRA Scramble" with `attachment://rubiks_cube.png`, the decoded picture as the file, and a new timer's buttons (its owner, puzzle and the command's token); the Scrambler down sends `ScrambleFailed` with no file and no buttons; a picture that can't be decoded fails. |
| `command/stopwatch_test.go` | `arg` optional with 14 choices; a public type 4 with the prompt and a new Ready timer, 3x3 when `arg` is left out. |
| `component/timer_test.go`, `session/session_test.go` | The timer: see `timer.md`, "Testing". |
| `component/reminder_test.go` | The menu: ephemeral, 25 options within Discord's lengths, values unique, "Other" last; every listed zone parses and its form ID fits in 100 characters; the button answers anyone with the menu; a listed zone opens `reminder/time/America/New_York` with one Label, "Other" `reminder/custom` with two; an unlisted value gets the router's `CommandFailed`; both forms' exact JSON (type 9, Labels of type 18 holding type-4 inputs); a submit of each form passes the user, time and zone to `SetReminder`, and each of the four replies, in Python's words. Helpers `choose`, `submit` (inputs inside Labels, as Discord sends them), `modal` and `fakeSetReminder` (parses as the use case does) in `component/mock_test.go`. |
| `command/daily_test.go` | No options; through a real router: today's scramble as an ephemeral type 4 (the prompt, "Your 3x3 Scramble" with `attachment://daily_rubiks_cube.png`, the prepared picture) with a new timer for the challenge's date, then the ephemeral offer with `RemindMeButton()`; no follow-up when not offered; "already did" for a plain, a +2 and a DNF entry and "not generated", each in exact words, ephemeral, with no picture, timer or offer; a failed read and a failed picture give the ephemeral `CommandFailed` with no timer or offer. `timersLeft` counts the timers a call leaves by letting them time out in `synctest`'s fake time (the store has no count). |
| `command/algorithm_test.go` | Both definitions: `arg` optional, its choices every group by name with the slug as value. No `arg`: the "No algorithms selected" prompt with the menu and the buttons. A group (PLL Edges Only): page 1, H, with `H.png` and the user's ID in the buttons. With no pictures, OLL 21 as text with no file. An unknown slug gets the private error. |
| `component/algorithm_test.go` | The menu opens page 1 of a group as a type 7, and lists all 15 OLL groups; Back and Next move one page, with the buttons disabled at the ends; a click from a page already left is a bare type 6; someone else's click gets the ephemeral "This view is not for you." and changes nothing; malformed IDs and unknown groups get `UnknownComponent`; a page with no picture sends an empty `attachments`, and one with a picture leaves `attachments` to the client; text only with no images; the view with no group; every custom ID within 100 characters and unique in its message. |
| `command/train_test.go` | `set` a required choice of the three, `case` optional free text; after a deferral, the scramble with its picture and both buttons, for a random case (not named) and a chosen one (found in any case, named); an unknown case refused privately with no deferral and no use case call, for each set; the Scrambler down: the failure with only Next. |
| `component/train_test.go` | Show algorithm answers someone else privately, with a picture for PLL and OLL and none for F2L; Next edits after a type 6, keeping the choice; someone else's Next refused with no use case call; a Next that fails (the Scrambler down, a bad picture, an unknown case) edits in the failure with `attachments: []` and no `content`, and a second press brings a scramble; malformed IDs get `UnknownComponent`; every custom ID within 100 characters. |
| `catalog/catalog_test.go`, `preload_test.go` | 57 OLL, 21 PLL and 41 F2L cases; `FindCase` in any case; `CaseIDs` in order; every case in exactly one group with `algorithms.json`'s moves; the groups and their case order; `load` refuses a group case with no moves; `ParseSet`. `Preload`: every key read and kept, a failed key left out and reported with the first error, at most 8 reads at once, the timeout, and the zero `Images`. |
| `storage/client_test.go`, `platform/sigv4/sigv4_test.go` | `GetObject` against an `httptest` server: the signed path sent as signed, errors with the status and S3's code (never the secret), an object over 5 MiB refused, the AWS URL from the bucket and region, `NewClient` refusing a missing field or a bad endpoint. The signature matches AWS's `get-vanilla` example; the time is signed in UTC; the empty-payload hash; path encoding. |
| `command/reminder_test.go` | Three subcommands in Python's order, and their three route keys; `set` answers with `TimezonePicker()`; `show` (none, on, off, a failure with its error) and `disable` (none, turned off, a failure with its error) in Python's words, ephemeral, for the user who asked. |
| `command/check_test.go` | `puzzle` required with every puzzle, both texts required with their lengths; a private deferral, then solved, not solved, refused moves (the Scrambler's reason, no error to log), an outage (`CheckFailed`, its error logged) or another error edited in; a missing option fails privately with no deferral. |
| `command/leaderboard_test.go` | After a deferral, the embed with the server's name and the times, for the interaction's guild; no entries is a public text in the edit; in a DM, an ephemeral `GuildOnly` **with no deferral** and no use case call; a use case error edits in the public `CommandFailed`. |
| `command/command_test.go` | Every definition is valid for Discord (names, descriptions, and every option: name, description, required before optional, at most 25 choices, a string's maximum length), names are unique, each command has a handler or exactly one per subcommand option (`checkHandlers`), `Definitions` keeps order; `Routes` yields `name`, or `name sub` per subcommand in name order; the helpers `find` and `runEmbedCommand`. |
| `command/help_test.go`, `invite_test.go` | Public type-4 reply with one embed; title, color, the 15 `/help` fields (none inline), and the invite link with the app ID. |
| `command/time_test.go` | The `puzzle` option (14 choices, pyraminx → `PYRA`, 3x3 one-handed → `3x3OH`); 3x3 when left out; no user row and no history answered ephemerally; the embed's title, color and three inline fields (`+2` shown with its 2 s, DNF with its stopped time, a DNF average, N/A); a use case error and an unknown puzzle are errors. |
| `command/personal_bests_test.go` | No user row and no bests answered ephemerally; the gold embed, with N/A for an unset best and no inline field; the Level field with no Ao12, over a minute, on a barrier and at the fastest level, and no such field for the 4x4. |
| `command/delete_time_test.go`, `adjust_time_test.go` | `timeid` a required integer, `operation`'s two choices; the input passed to the use case; the public confirmation; each refusal mapped to its ephemeral message (wrapped errors too); the two `+2` refusals differ; a use case error, a missing `timeid` and an unknown operation are errors, with no use case call. |
| `command/mock_test.go` | Helpers only: the twelve fake use cases, `newTimers` and `wantNewTimer` (a reply's timer buttons, and the timer they name), `commandIn`, `strOpt`, `intOpt`, `run`, `wantText`, `wantEmbed`, `optionNamed`, and `route` (in server `testGuildID`) and `routeDM` with `recordingResponder` (a command through a real router, every route of `Routes()`, recording callbacks, edits and follow-ups in order). |
| `embed/solve_test.go` | `Seconds` (padding, over a minute), `Mean` (DNF), how a `+2` and a DNF are shown, both `/adjust_time` confirmations. |
| `embed/leaderboard_test.go` | The whole embed (title, blue, a line per member with their place, shared on a tie, and its dot escaped, a level only for those who have one, `+2` and DNF shown as in `/time`, order kept, the footer); no footer without levels; the limit: a list ending exactly at 4,096 characters is shown whole, and a longer one is cut to make room for "…and N more." |
| `discord/interaction_test.go` | User from `member.user` in a server and from `user` in a DM; snowflakes; nested subcommand options with raw values; bad JSON, no ID, no token. `StringOption` / `IntOption`: found, left out, below a subcommand, and the wrong JSON type. Components: a button's `custom_id` and type, a select's values, and both with a numeric `data.id` (Discord's own button example, `"id": 2`); a modal's inputs from Labels and from action rows; a command has no component data. |
| `discord/component_test.go` | The JSON of each component, with its `type` written by the component: a button, a disabled button with an emoji, an action row, a select, a Label holding a text input. |
| `discord/message_test.go` | A callback's JSON: a message, a bare type 6, a modal sent as `data`. `Components` and `Attachments`: nil is left out, empty is sent as `[]`. `withAttachments` lists only the new files, even over an empty list. |
| `discord/apiclient_test.go` | Method, path, `Content-Type` and JSON body of the callback, the edit, a follow-up and both overwrites; the callback body is sent again after a 429. With files: the multipart parts in order (`payload_json` with `attachments`, then `files[0]` with its name and `image/png`) on the edit and on the callback, the caller's message left unchanged, and the whole multipart body sent again after a 429. A 429 whose wait outlasts the request's deadline returned at once after one attempt, its body readable; a wait with no deadline cut short by a cancel. |
| `discord/service_test.go` | 204 and 200 succeed; a 400 carries Discord's message; the token appears in neither an error status nor a connection error, nor in a failed edit's or follow-up's 404; guild 0 uses the global path; the edit is a PATCH of `@original`, a follow-up a POST to the interaction's webhook. `GuildMemberIDs` against a fake guild of 0, 3, 1,000 and 2,500 members: every ID in order, `limit=1000`, each `after` the highest ID of the page before, and one request more than the full pages; a member without `user` skipped; a full page that doesn't move is an error after one request; a 403 names `GET /guilds/{guild}/members`. `GuildName` decodes, and a 404 names `GET /guilds/{guild}`. `SendDM`: the DM channel opened with `{"recipient_id":"500"}`, then the message posted in it; a 403 with code 50007 or 50278 matches `usecase.ErrRecipientUnreachable`, one with 50013 doesn't, a long 429 matches `usecase.ErrRateLimited` after one message attempt, and each is an `*APIError` naming the message route. `SendMessage`: the embed posted to the channel; a 403 is an `*APIError` with its status and code. |
| `discord/guild_test.go`, `permissions_test.go` | `DecodeGuildCreate` on a trimmed real payload (string snowflakes and bit sets, extra fields ignored), a null `system_channel_id`, and refusals; `ChannelPermissions` in 12 cases (owner, administrator, @everyone and role bases, each overwrite level and their order) and `Has`. |
| `discord/member_cache_test.go` | Kept until exactly the TTL, then fetched again; guilds are separate; a failure isn't kept; 10 callers at once make one fetch (checked to fail with the per-guild lock removed); adding a guild removes expired and never-filled entries; a fetch in progress, first or refresh, keeps its entry when another guild is added, so the next caller doesn't fetch again (fails with the old sweep: 3 fetches); `Stop` cuts a fetch in flight short and refuses later ones without reaching the source (fails with a no-op `Stop`). |
| `discord/mock_test.go` | Helpers only: `testClient` (points the real `apiURL` at an `httptest` server), `recordingServer` (records the last request), `memberServer` (pages a fake guild's members as Discord does, recording each query), `fakeGuildSource`. (`dmServer`, Discord's side of a DM, is in `service_test.go`.) |
| `config/config_test.go` | `Load`: see `config.md`, "Tests". `AppID` and `DevGuild`: set, empty, not a number, negative. `S3Config.Enabled`: empty is off, full is on, and each missing key of a partly filled section is named. |

### Live check

Requires `config.yaml` with the **test bot's** `token` and `application_id`, and `dev_guild_id` set to the test server.

1. `go run ./cmd`: the logs show `config loaded source=config.yaml`, `postgres pool ready`, then `algorithm pictures …` (see "The picture preload"), `commands registered scope=guild guild=… count=18` (17 before `/level_roles`, 14 before `/solve`, `/check` and `/train`, 12 before `/oll` and `/pll`, 11 before `/daily`, 10 before `/reminder`, 9 before `/stopwatch`), then `gateway: all shards ready`.
2. In the test server, `/help` shows a blue embed with 15 fields, and `/invite` shows a green embed whose link opens the bot's install page. The link needs Default Install Settings on the test app (Installation page). Each logs `endpoints: interaction handled`.
3. `SELECT command_name, usage_month, usage_count FROM command_track;` shows `help` and `invite`.
4. The solve commands need solves in the dev database, which only the timer (phase 5) creates, and a refused command creates no user row (the refusal rolls back `EnsureUser`). The vault note `Testing/Solve Commands Live Check.md` has the seed (`Testing/Solve Commands SQL/seed-solves.sql`, run with `-v me=<Discord ID>` into `postgres18`'s `cubecrafter`), a 15-step script with every expected reply, and the queries that check the database afterwards. Rows inserted by SQL have no `user_stats` row, so `/personal_bests` says there are none until an adjust or a delete recomputes them. Run on 2026-12-12: every reply and the final database state matched.
5. `/leaderboard` needs the **Server Members intent enabled on the test application** (Developer Portal, Bot page). Production's approval doesn't cover the test app, but a bot in under 100 servers only has to switch it on. Without it the reply is the public `CommandFailed`, and the log shows Discord's refusal of `GET /guilds/{guild}/members` (expected: a 403; note what it really is). With no entry today: the public "No daily solves found for today." Then insert a `daily_solves` row dated today (UTC) for your own user and one for a user who isn't in the server. Only yours shows, under "<server>'s Daily Leaderboard". A second `/leaderboard` within 5 minutes makes no member request, so its `took` is lower. Run on 2026-12-13: the test application already had the intent enabled; "no entries" (1.23 s), then the embed with only the owner's `14.34s (+2)` and not the non-member's faster 9.00 (1.07 s, a gap too small to prove the cache hit); `command_track` counted `leaderboard`; no warning or error. The test entries were deleted afterwards.

6. **The timer** (step 5.2). `/stopwatch`: Start, Stop, +2, +2, DNF, Confirm, checking the message at each step, then the `solve_times` row (`raw_cs` and `penalty` apart) and the recomputed `user_stats`. A second account's click is refused privately; Stop before Start is refused. Six idle minutes disable the buttons under "Your timer session has timed out." A fast double Confirm writes one row; Delete is present on this timer. `/scramble` carries the buttons, and Start keeps the picture. After a restart, a click answers "This timer is no longer active." This run also settles the two edit rules above. **Run on 2026-12-13, everything as expected**, 51 interactions with no warning or error:
   - 6 solves saved, each `raw_cs` matching the gap between the Start and Stop log lines (each line's time less its `took`) to the hundredth; a DNF kept its 11.61 raw, a +2 its 8.01. Bests recomputed (single 5.92, Ao5 11.70, checked by hand; Ao12 empty, every window having two DNFs). Gold with "New Personal Best Single!" twice and "…Ao5!" once.
   - Delete and Cancel wrote nothing. Clicks answered in 190–670 ms, Confirms with their deferral in 320–650 ms; the first `/scramble` took 12.2 s (the Scrambler starting, 14.4).
   - Two timeouts, each exactly 6:00 after the last click that changed the timer: one through the `/stopwatch` command's token (its only other click, Stop before Start, was refused and didn't restart the wait), one through a Start click's token. The owner saw the timed-out line, the buttons greyed out, and the "Timer Started!" embed and the picture kept.
   - A fast double Confirm wrote one row, but only one Confirm reached the bot: Discord's client didn't send the second click while the first was pending. The store's own guard is covered by `TestTimerConfirmTwice`.
   - A second account's Stop and Cancel on the owner's running timer were refused, and wrote nothing (no user row for that account).
   - After a restart, Start on an older timer answered "This timer is no longer active." (1.41 s: the restarted bot's first REST call).
   - `command_track` counted `stopwatch` and `scramble`.

7. **`/reminder`** (step 5.3). After each round, read the log and `SELECT * FROM daily_reminders;`. With nothing set, `/reminder show` and `/reminder disable` give their two "no reminder" lines. `/reminder set` → Europe/London → `9:00`: "Invalid time"; then pick from the same menu again, and note whether choosing Europe/London a second time still opens the form. Europe/London → `09:00`: set, and the row is `09:00`, `Europe/London`, active, `last_sent_date` NULL. Other → `21:30` and `Mars/Olympus`: "Unknown IANA timezone". Other → `21:30` and `America/Argentina/Buenos_Aires` (two slashes, not listed): set, **the same `reminder_id`**. `/reminder show` (On), `/reminder disable` (now off), `/reminder show` (Off). The second account sets Asia/Tokyo `07:00`: a new user row and reminder. After a restart, the old menu still opens a form. `command_track` counts `reminder_set`, `reminder_show` and `reminder_disable`. **Run on 2026-12-16, everything as expected but one known limit**, 35 interactions over two runs with no warning or error:
   - Show and disable with nothing set gave their two lines (the owner, then the second account). A bad time and an unknown zone (`Mars/Olympus`) were refused, each writing nothing.
   - Listed zones saved (America/Chicago, Asia/Tokyo, America/Denver), and so did "Other" with `America/Argentina/Buenos_Aires`, updating the same `reminder_id` 1. Setting again after `/reminder disable` turned the reminder back on.
   - Show On, disable, show Off. The second account got a new user row and its own reminder.
   - After a restart, the second account chose from a menu the old process had sent, and its form saved (`13:00 America/Denver`).
   - `command_track`: `reminder_set` 9, `reminder_show` 4, `reminder_disable` 3, matching the log; `count=11`.
   - Replies in 127–758 ms; one refused "Other" form took 1.55 s, not in the zone lookup (under 1 ms, measured) but in the callback to Discord, which the log doesn't split.
   - **Choosing the same zone again after a refusal sends nothing** (see "The reminder flow"): another zone first, then Europe/London, opened the form.
   - Gaps in `reminder_id` (1, then 5) and `user_id` (2, then 25) are PostgreSQL's: `INSERT … ON CONFLICT DO UPDATE` takes the next identity value even when it updates. Neither ID is shown to users.

8. **`/daily`** (step 5.4). Since phase 6 the daily scramble job writes today's row at boot (`jobs.md`). This run predates it, so the row was inserted by hand: `scramble_date` the UTC date (`(now() AT TIME ZONE 'UTC')::date`), `puzzle_type` `3x3`, and the scramble and picture of a saved Scrambler response. Before the insert, `/daily` answers "Daily scramble not generated yet. Come back later." After it: a private timer with the scramble and the picture; after Stop, Confirm, +2 and DNF with **no Delete**; Confirm writes a `daily_solves` row dated today and a `solve_times` row; `/daily` again answers "You already did your daily, your time is …"; `/leaderboard` lists the entry. An account with a reminder gets no offer; one without gets the private offer, whose button opens the time zone menu. Two `/daily` timers confirmed one after the other: the second answers "Solve Not Saved" and writes nothing. **Run on 2026-12-17 (the daily of 2026-12-18 UTC), everything as expected**, 20 interactions with no warning or error:
   - "Not generated" first (266 ms, no user row written). Then the owner's timer: no offer (reminder 1 set), no Delete, a +2 on and off, Confirm: `daily_solves` #3 and `solve_times` #23, 10.02 s Completed, matching the gap between Start and Stop. `/daily` again: "…your time is 10.02s…". `/leaderboard`: 10.02s.
   - The second account, its test reminder deleted first: its timer came with the offer; the button opened the menu, and the account saved 09:00 America/New_York (reminder 8). Its second `/daily`, 9 s later, came with **no** offer.
   - Its two timers, confirmed in turn: the first wrote `daily_solves` #4 and `solve_times` #24 (3.99 s); the second showed "Solve Not Saved" and wrote nothing, its solve included.
   - Each Confirm edited the private timer through `PATCH …/@original` with the click's token: the request the 6-minute timeout sends, so the timeout edit on a private message has worked live too.
   - `/daily` 0.28–1.07 s with no deferral (the slowest the first one to prepare the picture); `command_track` counted `daily` 5 times, matching the log; the clicks and the form weren't counted.
   - Not seen live: a Confirm creating the user row (both accounts had one). `StartDaily`'s no-row path is unit-tested.

9. **`/oll` and `/pll`** (step 5.5). Upload the 78 pictures as `oll/{id}.png` and `pll/{id}.png`, make a read-only key whose policy grants `s3:GetObject` on `arn:aws:s3:::<bucket>/*`, and fill in the `s3:` section. Start the bot and check the preload line. Then: `/oll` with no `arg` (the prompt), a group from the menu, `arg:` straight to a group (the two new ones, Square Shape and Knight Move Shape), Back disabled on page 1 and Next on the last, the picture changing with the page, `/pll` the same, a second account's click refused privately. Leave a message open with a picture, restart, and click it: it still pages. Then empty the `s3:` section, restart (`algorithm pictures off`), and click Next on a message that had a picture: the picture goes. **Run on 2026-12-18, everything as expected** over four starts, 36 interactions with no warning or error after the first start:
   - A start that S3 refused loaded none (`loaded=0`, all 78 missing) and ran text only, as designed. The next loaded **78 in 1.42 s** (1.33 s the time after).
   - Square Shape opened from the menu and paged to 2 of 2; Knight Move Shape to 4 of 4; every page of PLL's Adjacent Corner Swap (12), and a Back. Pages answered in 270–1,150 ms. `arg:` opened a group straight away (confirmed by the owner: the log records `oll` either way).
   - The second account's clicks on the owner's message, before and after a restart, answered in 212–340 ms, the time of a small ephemeral reply with no upload, against 310–1,150 ms for the owner's picture edits. The owner saw nothing wrong; the refusal's text is unit-tested.
   - After a restart, old `/pll` and `/oll` messages paged with their pictures.
   - Text only (no `s3:` section): pages showed with no picture, and Next on a message that had one removed it (confirmed by the owner): the live check of `"attachments": []`.
   - `command_track`: `oll` 3 and `pll` 1, from none, matching the log.
   - Not opened live: most OLL groups, PLL's other two. Every case's reachability and picture key are unit-tested.

10. **The jobs and the welcome** (phase 6): see `jobs.md`, "Live check".

11. **`/train`**: for each set, a random case and a chosen one; Show algorithm from the owner and from a second account (private both times); Next from the owner, and refused from the second account; both buttons after a restart. **Run on 2026-12-26** on the test bot, and the owner reported that all of it worked, except the buttons after a restart, which weren't tried: only the tests cover them. Tried again in production on 2026-12-27.

The member list's paging past 1,000 members and the DM refusal can't be seen on a small test server: their unit tests are the evidence.

DMs can't be checked live with `dev_guild_id`, because guild commands don't appear there. `discord/interaction_test.go` covers a DM interaction (`user` instead of `member.user`, guild 0). A live DM check would need global registration on the test app, and then the test server shows every command twice until the global set is overwritten with an empty list.

**`/check`** was tried by the owner on the test bot on 2026-12-26, where every case passed, and in production on 2026-12-27. Not confirmed: whether an iPhone turns `--` into a long dash. The cases, all answers private: a right and a wrong solution, a typo in either text, a curly apostrophe, a megaminx scramble pasted with its line breaks, a Square-1 solution written `(1, 0)/(3, 0)`, and on an iPhone a megaminx `R--` typed by hand.

## Build order

Step 5.1 built the router side of components, modals, type-6 deferral, follow-ups and subcommands; step 5.2 the timer (`timer.md`), the first component that is sent; step 5.3 `/reminder` and its select → modal flow; step 5.4 `/daily`, the first `FollowUp`; step 5.5 `/oll` and `/pll`, with paging whose state lives in the `custom_id`, and the S3 preload. The private deferral (`DeferPrivate`) came after them, for the commands that send a user's moves to the Scrambler. `/solve`, `/check`, `/train` and `/level_roles` came later too, and all 18 commands are registered.
