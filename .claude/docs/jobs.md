# Background jobs and the welcome message

The bot does five things on a schedule, none started by a user: it writes the daily challenge, sends daily reminders, rotates its status, logs what it holds (goroutines, memory, database connections, timers; added 2026-12-20), and posts its server count to two bot lists. It also posts a welcome embed when it is added to a server, and sends its command list to DiscordBotList once per start (added 2026-12-28). Built in phase 6 (Build Plan 8, 10).

Fixed choices: the jobs start once every shard is READY and stop at shutdown; each runs once at start, then on its schedule; runs of one job never overlap; the schedule code (`app/platform/scheduler`) knows nothing about what a job does; every user-visible string is in `embed/`.

References:
- <https://docs.discord.com/developers/resources/user> (Create DM), `resources/message` (Create Message), `topics/opcodes-and-status-codes` (JSON error codes)
- <https://docs.discord.com/developers/events/gateway-events> (Guild Create, Ready, the Activity types), `topics/permissions` (Permission Overwrites)
- <https://docs.top.gg/api/v1/projects> (metrics), <https://docs.discordbotlist.com/bot-statistics>, <https://docs.discordbotlist.com/commands-list>

## Files

| File | Contents |
|---|---|
| `app/platform/scheduler/scheduler.go` | `Job{Name, Next, Retry, Run}`, `Every(d)`, `DailyUTC(h, m)`, `Runner` (`Start`, `StartWhen`, `Wait`). Standard library only. |
| `app/usecase/generate_daily.go` | `GenerateDailyScramble`, `GenerateDailyResult{Date, Created}`. |
| `app/usecase/dispatch_reminders.go` | `DispatchReminders`, `DispatchResult`, `remind` (one reminder), `reminderLimit` (15 s for one reminder) and `reminderSendLimit` (10 s for its message). |
| `app/usecase/ports.go` | `Notifier` (`RemindDaily`), `ErrRecipientUnreachable`, `ErrRateLimited`. |
| `app/endpoints/job/` | `job.go` (`Deps`, `All`, the interfaces `DailyScramble`, `Reminders`, `Gateway`, `StatsPoster`), `daily_scramble.go`, `reminders.go` (also `DMReminder`, the `Notifier`, and `DMSender`), `presence.go`, `botlists.go`, `runtime.go` (`PoolStats`, `Timers`). |
| `app/endpoints/event/welcome.go` | `Welcome` (the `endpoints.GuildJoinHandler`), `welcomeChannel`, `MessageSender`, `BotUser`. |
| `app/endpoints/embed/jobs.go`, `welcome.go` | `DailyReminderDM`, `Statuses(servers)`, `Welcome()`. |
| `app/adapter/discord/` | `SendDM`, `SendMessage` and `*APIError` (`service.go`), `CreateDM`, `CreateMessage` (`apiclient.go`), `channel.go`, `guild.go` (`DecodeGuildCreate`), `permissions.go` (`ChannelPermissions`). |
| `app/adapter/discord/gateway/` | `Event.Joined`, `Manager.UserID()` (see `gateway.md`). |
| `app/adapter/topgg/client.go`, `app/adapter/botlist/client.go` | `PostStats(ctx, guilds)` for each list, and `botlist`'s `PostCommands(ctx, cmds)`. |
| `cmd/main.go` | The wiring, `botListPosters`, and `postCommands` (the command list, once per start). |

**Dependencies:** `scheduler` imports only the standard library. `job` imports `scheduler`, `usecase` (result types), `embed`, `discord` and `gateway`; `event` imports `endpoints`, `discord` and `embed`. The use cases import only the domain and `usecase`, as `usecase_test.go` requires: `DispatchReminders` reaches Discord through `Notifier`, whose one method is named for its intent so the message text stays in `embed`.

## The scheduler

```go
type Job struct {
    Name  string
    Next  func(now time.Time) time.Time   // when to run again after a run that ended at now
    Retry time.Duration                   // a failed run is tried again this soon, never later than Next
    Run   func(ctx context.Context) error // errors are logged by the Runner
}
```

- **Every job runs once at start**, then at `Next`. `Every(d)` is each multiple of `d` on the clock (`Every(time.Minute)` at :00 of each minute, `Every(time.Hour)` on the hour UTC); `DailyUTC(0, 0)` is midnight UTC.
- **Runs never overlap.** The next run is scheduled from when one ends, so a run longer than its interval skips the slots it covered.
- **A failed run** is logged at Warn (`scheduler: job failed job=… err=… next=…`) and tried again at `min(now+Retry, Next)`. With `Retry` 0 it waits for `Next`. A panic is a failure, with its stack in the error.
- **Shutdown:** a job's context ends, its sleep returns at once, and a run in progress sees its context end. A run that fails only because of that isn't logged. `Wait` returns once every loop has stopped.
- `StartWhen(ctx, ready, jobs...)` waits for `ready` (or for `ctx`) before starting the jobs; `Wait` covers that wait too.

## The five jobs

| Job | Schedule | Retry | Does |
|---|---|---|---|
| `daily-scramble` | at start, then 00:00 UTC | 5 min | `GenerateDailyScramble`: if today's (UTC) challenge exists, nothing, without asking the Scrambler; else a 3x3 scramble with its picture, inserted with `ON CONFLICT DO NOTHING`. Logs `job: daily scramble created` or `… already there` with the date. |
| `reminders` | at start, then each minute | — | `DispatchReminders` (below). Logs `job: reminders checked due=… sent=… already_played=… unreachable=… failed=…` only when one was due; each failure at Warn; an unparsable stored schedule once per process. |
| `presence` | at start, then every 15 min | — | The next of `embed.Statuses(GuildCount())` through `UpdatePresence` (op 3 on every shard): Watching "/scramble for N servers", Competing "/daily", Watching "Begging for review on https://top.gg/bot/…". Not logged. |
| `runtime` | at start, then every 15 min | — | Logs what the bot holds (below). Never fails. Added 2026-12-20 for phase 7's 72-hour soak; it stays in production. |
| `topgg`, `botlist` | at start, then hourly | — | `PostStats(GuildCount())`. Only in production (below). Logs `job: server count posted list=… servers=…`. |

### The runtime line

```
job: runtime goroutines=… heap_mb=… sys_mb=… pool_total=… pool_acquired=… pool_idle=… pool_max=… pool_waits=… pool_wait=… timers=… guilds=…
```

| Field | Source | Read over days |
|---|---|---|
| `goroutines` | `runtime.NumGoroutine()` | Each interaction, timer and job adds a few for a while; a count that keeps climbing between quiet hours is a leak |
| `heap_mb`, `sys_mb` | `runtime.ReadMemStats`: `HeapAlloc`, `Sys`, in MiB to one decimal | The heap rises and falls with the garbage collector; `sys_mb` is what the process got from the OS |
| `pool_total`, `pool_acquired`, `pool_idle`, `pool_max` | `pgxpool.Stat`: `TotalConns`, `AcquiredConns`, `IdleConns`, `MaxConns` (10) | `pool_acquired` back at 0 when quiet; one stuck above 0 is a connection never released |
| `pool_waits`, `pool_wait` | `EmptyAcquireCount`, `EmptyAcquireWaitTime` (cumulative since start; the wait rounded to the millisecond) | Requests that found no idle connection and waited. Growing steadily means the pool is too small for the load |
| `timers` | `session.Store.Len()` | Every timer times out after 6 idle minutes, or 14 while it is running, so this returns to 0 when nobody is using one |
| `guilds` | `GuildCount()` | The server count, as the status shows it |

`job` doesn't import pgx: `cmd/main.go` passes `Deps.Pool`, a closure over `pool.Stat()` returning `job.PoolStats`. Tests: `TestRuntimeJobLogs` (`runtime_test.go`), `TestStoreLen` (`session_test.go`).

There is no guild-count job: `gateway.Manager.GuildCount()` is live (READY, GUILD_CREATE, GUILD_DELETE), and the presence and bot-list jobs read it when they run. There is no database keep-alive either: `pgxpool`'s health check does that.

### Daily reminders

`DispatchReminders.Execute` reads every active reminder (`ActiveDailyReminders`, one query), then for each one that `Schedule.IsDue(now, LastSent)` (`remind`, one reminder):

```mermaid
flowchart TD
    A["A due reminder"] --> W{"Today's challenge<br/>written?"}
    W -->|"no"| DF["Deferred, not marked"]
    W -->|"yes"| B{"Read: entered today's<br/>UTC challenge?"}
    B -->|"read failed"| F1["Failed, not marked<br/>the next minute tries again"]
    B -->|"yes"| P["AlreadyPlayed, no DM"]
    B -->|"no"| E["Send the DM, 10 s"]
    E -->|"429"| RL["Deferred, not marked<br/>the check stops"]
    E -->|"sent, 50007/50278,<br/>timed out, other error"| M["Mark it sent"]
    P --> M
    M -->|"mark failed"| MF["Failed: a sent DM<br/>goes again next minute"]
    M -->|"after a timeout"| TO["The check stops"]
```

- **Today's challenge first.** The DM says "run `/daily`", so a due reminder waits, unmarked and counted `Deferred`, while today's challenge isn't written (`GetDailyScramble`, looked up once per check, at the first due reminder). The midnight scramble job and the reminders start together at 00:00 UTC, and the Scrambler can be slow or away; a reminder due then goes out at the first check after the challenge exists. Python sent it anyway.
- **Which daily counts as played** is the UTC challenge (`challenge.DateFor(now)`), the one the DM asks the user to play: Build Plan 14.11, decided by the owner on 2026-12-19. Python checked the user's local date, which differs from the challenge date in the evening west of UTC (20:00 in Los Angeles is already the next UTC day).
- **Marked after the message** (the owner's choice, 2026-12-19, as Python does): read, send unless played, then `MarkReminderSent`, an unconditional `UPDATE`. The mark follows every outcome but a 429: sent, already played, DMs closed, timed out or another error, so a reminder isn't tried every minute; a user with closed DMs would otherwise draw a 403 each minute, which counts toward Cloudflare's invalid-request ban. **The cost:** a mark that fails after a DM went out leaves the reminder unmarked, so the next check sends it again (every minute while the database takes reads but refuses writes). A reminder that was due when the check read it is sent and marked even if its owner turns it off or moves it a moment later: it was due (the owner's rule). This replaces phase 6's mark-first order, a Claude call, and the review's compare-and-mark.
- **The day stored is the user's local date** (`daily_reminders.last_sent_date`), so a reminder fires once per local day (see CLAUDE.md, data conventions).
- **Rate limits.** A DM refused with a 429 sent nothing (`usecase.ErrRateLimited`): it isn't marked, it counts as `Deferred`, and the check stops, so it and the reminders not reached go out at a later check. `Client.Do` returns the 429 at once when Discord's wait wouldn't fit in the message's time, rather than sleeping into a timeout. A DM that **times out** is marked like any other attempt (it may have gone out), and the check stops too, since the next ones would likely fare the same. Python's library waited out any 429, with no cap.
- **Shutdown** is checked only before a reminder starts; the ones not started wait for the next check. A started reminder finishes, read, message and mark, under its own context that shutdown doesn't cancel, within `reminderLimit` (15 s), the message within `reminderSendLimit` (10 s) of it. So a shutdown can't cut off the mark after a DM went out, which would send that DM again after the restart.
- **The message** is `embed.DailyReminderDM`, Python's words, sent by `job.DMReminder` through `discord.Service.SendDM`: `POST /users/@me/channels` with `recipient_id` (Discord returns the DM channel, the existing one if open), then `POST /channels/{id}/messages`. A 403 with code 50007 ("Cannot send messages to this user") or 50278 (no mutual guilds) wraps `usecase.ErrRecipientUnreachable` and counts as `Unreachable`; a 429 wraps `usecase.ErrRateLimited` (above). Discord warns that opening many DMs quickly can get a bot rate limited; these are opt-in, one per user per day.

### The bot-list posts

- **Only in production.** `botListPosters` in `cmd/main.go` returns a poster only when its token is set **and** `discord.dev_guild_id` is empty (commands registered globally, as only production does); otherwise it logs `bot-list posts off: commands are registered to a dev guild` or `… no topgg or botlist token`. The second condition is there because Top.gg's v1 API knows the bot by its token alone, so a dev bot with a token would post its own count. DiscordBotList's URL carries the application ID, so it refuses another bot (`404 Bot does not exist`).
- **Top.gg** uses its **v1** API, the owner's choice: `PATCH https://top.gg/api/v1/projects/@me/metrics`, `Authorization: Bearer <token>`, `{"server_count": N}`, 204. A legacy v0 token (Python's, raw in `Authorization` on `POST /api/bots/{id}/stats`) is refused by v1, so `topgg.token` must be a v1 project token. A post logs `job: server count posted list=topgg servers=N`. The config is read once at startup, so a token changed on a running bot is used from its next start.
- **DiscordBotList:** `POST https://discordbotlist.com/api/v1/bots/{app id}/stats`, `Authorization: <token>`, `{"guilds": N}`, as Python sent.
- **The command list, DiscordBotList only:** `POST https://discordbotlist.com/api/v1/bots/{app id}/commands`, `Authorization: Bot <token>` (this route's docs ask for the `Bot ` prefix, the count's don't), the body the same array Discord gets (`command.Definitions`, computed once for both). `postCommands` in `cmd/main.go` sends it **once per start**, on its own goroutine so a slow DiscordBotList doesn't delay the start. It isn't a job, the owner's choice: commands only change with a deploy, which restarts the bot. The cost: a failed post isn't retried, so the page keeps its old list until the next start. The same production-only condition covers it.
  - Only this page of the docs mentions the prefix, and it works: after the first deploy, on 2026-12-28, the bot's page listed every command once (19 entries, since it shows `/reminder` as its three subcommands). The docs don't say whether a post replaces the list or adds to it. After the second start that sends it, on 2027-01-01, there were still 19 entries, none twice. That fits a list that is replaced, but a failed post would look the same, and the log line (`commands posted list=botlist`) wasn't read. **`/level_roles` settles it** at its first start in production, since it shows as `on` and `off`: 21 entries means replaced, 40 means added to, and 19 means the post failed.
- Errors name the route (`PATCH /api/v1/projects/@me/metrics`, `POST /api/v1/bots/{id}/stats`, `POST /api/v1/bots/{id}/commands`), never the token. Each post has a 10 s HTTP timeout.

## The welcome message

When the bot is added to a server, it posts `embed.Welcome()` ("Welcome to Cube Crafter", Python's text) once.

- **Telling a join apart.** Discord sends GUILD_CREATE for three reasons (docs): to fill in each guild READY listed as unavailable, when a guild comes back from an outage, and when the bot joins one. The docs give no flag for the third. The shard keeps a guild set that READY fills with every guild, and an outage's GUILD_DELETE (`unavailable: true`) doesn't remove from it, so `Event.Joined` is true only for a GUILD_CREATE whose guild isn't in the set (`trackGuild`). A kick (a GUILD_DELETE without `unavailable`) removes the guild, so a later re-invite is a join. A guild joined while the shard had to identify again arrives in the new READY and gets no welcome. Joins are reported only once the session's READY has filled the set (`session.guildsKnown`, set by `onReady`, cleared by `resetSession`, kept across a resume): after a READY that doesn't decode, the set lacks the session's guilds, and every GUILD_CREATE filling one in would otherwise be a "join", a welcome in every guild of that shard.
- **Routing.** `Router.HandleEvent` passes a joined GUILD_CREATE, decoded by `discord.DecodeGuildCreate`, to the handler set with `OnGuildJoin`, under a 30 s timeout.
- **Where.** `welcomeChannel` takes the system channel if the bot has VIEW_CHANNEL, SEND_MESSAGES and EMBED_LINKS there, otherwise the first text or announcement channel, by position then ID (the order Discord lists them), where it has all three. Python checked only SEND_MESSAGES for the system channel and SEND_MESSAGES + EMBED_LINKS for the others; Discord's docs require only SEND_MESSAGES to post, so EMBED_LINKS is Python's rule, kept for both. Nowhere to post logs `event: no channel to post the welcome in` at Info; a 403 from Discord logs `event: welcome refused` at Info, as Python did; any other failure logs at Warn.
- **Permissions** (`GuildCreate.ChannelPermissions`) follow Discord's "Permission Overwrites": the owner may do everything; otherwise @everyone's role (it has the guild's ID) and each of the member's roles are joined, ADMINISTRATOR allows everything, then the channel's @everyone overwrite, the member's roles' overwrites together, and the member's own overwrite apply in turn, each removing its denied bits before adding its allowed ones. Bit sets arrive as strings. Two rules of Discord's permissions page are **not modelled**: implicit permissions (without VIEW_CHANNEL the other permissions in that channel are ignored; without SEND_MESSAGES, EMBED_LINKS, ATTACH_FILES, MENTION_EVERYONE and SEND_TTS_MESSAGES are), and timeouts (a timed-out member keeps only VIEW_CHANNEL and READ_MESSAGE_HISTORY; `GuildCreate` doesn't decode the timeout). The welcome is unaffected: it checks all three permissions at once with `Has`, and a timed-out bot's post is a 403, logged as refused. A new caller that checks one permission alone, such as EMBED_LINKS, would get a wrong yes and needs them added first.
- **The bot's own roles** come from the event: without the presences intent, which the bot doesn't request, GUILD_CREATE's `members` holds "only your bot and users in voice channels" (Discord). The bot's user ID is READY's `user.id` (`Manager.UserID()`). If the bot's member is missing anyway, the handler logs a Warn and posts nothing.

## Wiring and shutdown

```go
gw := gateway.NewManager(options)
router.OnGuildJoin(event.Welcome(discordService, gw, logger))

jobsCtx, stopJobs := context.WithCancel(ctx) // ctx ends at SIGTERM or Ctrl+C
topggStats, botList := botListPosters(cfg, appID, devGuildID, logger)
if botList != nil {
    go postCommands(ctx, botList, definitions, logger) // once per start, not a job
}
jobs := scheduler.NewRunner(logger)
jobs.StartWhen(jobsCtx, gw.Ready(), job.All(job.Deps{
    DailyScramble: usecase.NewGenerateDailyScramble(db, scrambles, clock),
    Reminders:     usecase.NewDispatchReminders(db, db, job.DMReminder{Sender: discordService}, clock),
    Gateway:       gw,
    TopGG:         topggStats, // nil: no job
    BotList:       botList,
    Log:           logger,
})...)
err = gw.Run(ctx)
stopJobs()  // also when the gateway stops for good, without a signal
jobs.Wait() // before the pool closes
```

At SIGTERM the jobs stop while the gateway drains its handlers. Nothing in a job outlasts the 20 s grace: a daily scramble waiting on the Scrambler is cut at 15 s (`callCutoff`, `scrambler.Client.Stop`), a reminder already started finishes within 15 s (its message within 10 s), a bot-list post has 10 s, and everything else ends with its context.

## Compared with the Python bot

`bot.py`: `daily_scramble_task`, `check_and_generate_daily_scramble`, `daily_reminder_task`, `_send_reminder_dm`, `rotate_status`, `get_servers_count`, `update_topgg`, `update_discordbotlist`, `keep_database_alive`, `on_guild_join`.

- **Kept:** the three statuses (rotation every 15 min), the reminder DM's text, the welcome embed's text and channel order, the daily scramble at 00:00 UTC and at start, best-effort DMs (a refusal is logged, the reminder still marked).
- **Changed:** the daily scramble retries every 5 min after a failure (Python waited for the next midnight or `on_ready`, so a Scrambler outage at midnight meant no daily that day); a reminder waits for the day's challenge; a rate-limited DM isn't marked and goes out at a later check (Python's library waited it out); a started reminder finishes through shutdown; the played check uses the UTC challenge date (14.11); the Competing status's name is `/daily` (Python's "Competing in /daily" displayed as "Competing in Competing in /daily"); the server count comes from the gateway (Python's REST call always used the production token, wrong in dev, Build Plan 12.6); the bot-list posts are really production-only (Python's docstrings said so, its code didn't); Top.gg's v1 API; EMBED_LINKS checked on the system channel too.
- **Dropped:** the guild-count job and the database keep-alive (above).

## Logs

At Info: `bot-list posts off: …` once at boot (in development), `job: daily scramble created|already there date=…`, `job: reminders checked due=… sent=… already_played=… unreachable=… deferred=… failed=…` when one was due (`deferred` every minute while today's challenge isn't written), `job: server count posted list=… servers=…`, `commands posted list=botlist count=…` once per start (production), `event: joined guild guild=… name=…`, `event: welcome sent|refused …`, `event: no channel to post the welcome in`.

At Warn: `scheduler: job failed job=… err=… next=…` (any failed run, with its next try), `commands not posted list=botlist err=…` (not retried), `job: reminder failed err=reminder N: …`, `job: reminders stopped early, the rest wait for the next check err=reminder N: …` (a 429 or a timed-out DM), `job: reminder skipped: its stored time or zone doesn't parse reminder=N` (once per process), `event: welcome failed`, `event: the bot's member is missing from GUILD_CREATE, skipping welcome`. At Error: `endpoints: dropping guild join`.

## Testing

```sh
go test ./app/platform/scheduler/ ./app/usecase/ ./app/endpoints/job/ ./app/endpoints/event/ ./app/adapter/topgg/ ./app/adapter/botlist/ ./app/adapter/discord/...
```

No database test is new: the jobs use existing queries (`ActiveDailyReminders`, `MarkReminderSent`, `GetDailySolve`, `GetDailyScramble`, `InsertDailyScramble`), each already tested against PostgreSQL.

| File | Covers |
|---|---|
| `scheduler/scheduler_test.go` | `Every` and `DailyUTC` tables (on the boundary, another zone). In `synctest`'s fake time: a run at start then on each minute; failures retried every 5 min until one succeeds, then the next day; a retry capped by midnight; a 90 s run with a minute's interval never overlapping; a run in progress seeing shutdown and `Wait` returning; a panic retried; `StartWhen` running nothing before ready, and nothing if cancelled first. |
| `usecase/generate_daily_test.go` | Today's exists: the Scrambler isn't called; created for the UTC date (20:00 in UTC-8 is the next day) with a 3x3 scramble and picture; an insert that loses the race keeps the first; a Scrambler failure writes nothing. |
| `usecase/dispatch_reminders_test.go` | **The clock moved, not waited for:** a 20:00 Los Angeles reminder over two days fires once each local day, storing the local date though the UTC date is ahead; played on the UTC challenge date: marked, no DM; played only on the local date: sent (14.11); a failed mark comes after the message, which went out, and leaves the reminder unmarked for the next check (the price of marking after sending); unreachable counted apart from another failure, both marked; bad IDs passed through; shutdown stops before the next reminder without cutting the message in flight. The review fixes (Review fixes, below): no challenge yet: deferred, unmarked, then sent once it is written; a 429 on the second of three: the first sent, the second left at yesterday's date, the third not reached, both sent at the next check; a timeout on the second: it is marked, the third goes at the next check; shutdown during the mark: the mark still written, so the DM won't repeat, the next reminder untouched. Fakes `ActiveDailyReminders`, `MarkReminderSent` (`markErr`, and `onMark`, which cancels the check mid-mark; a cancelled context gets the mark written and then its error, as a database can), `InsertDailyScramble` and `fakeNotifier` in `mock_test.go`; every test stores the day's challenge (`addChallenges`). |
| `job/job_test.go`, `presence_test.go`, `reminders_test.go` | A bot-list job only for a list with a poster; the posted count is the gateway's; the status cycles through the three activities, online, then starts again; `DMReminder` sends Python's exact text to the user. |
| `event/welcome_test.go` | `welcomeChannel`: the system channel; refused there, the first channel by position where the bot may post (not a voice channel, not a later one); an announcement channel; no system channel; nowhere. `Welcome`: sent with the embed, a 403 logged at Info, another failure at Warn, nowhere to post, the bot's member missing. |
| `topgg/client_test.go`, `botlist/client_test.go` | Method, path, `Authorization` (Bearer for Top.gg; for DBL the raw token with the count, `Bot <token>` with the commands), JSON body (the commands' with a subcommand and its option); a 401's error names the route and leaves out the token. |
| `discord/...` | `SendDM`, `SendMessage`, `APIError`, `DecodeGuildCreate`, `ChannelPermissions` (router.md, Testing); `Event.Joined` for each GUILD_CREATE case and READY's user ID (`gateway/shard_test.go`, `TestGuildCreateJoined`), and no join after an undecodable READY (`TestGuildCreateAfterUndecodableReadyIsNotAJoin`); a DM refused with a long 429 matching `ErrRateLimited` after one message attempt (`TestServiceSendDMRateLimited`); `Client.Do` returning a 429 at once when the wait outlasts the deadline (`TestDoReturns429WhenWaitOutlastsDeadline`). |

## Live check

Requires the test bot's `config.yaml` with `dev_guild_id` set (which also keeps the bot-list posts off), and `postgres18` with the dev data.

1. Start with no `daily_scrambles` row for today (UTC): the log shows `bot-list posts off: commands are registered to a dev guild`, `gateway: all shards ready`, then `job: daily scramble created date=…`, and `/daily` shows it. Restart: `job: daily scramble already there`, at once, and still one row.
2. The bot's status reads "Watching /scramble for N servers", N the test bot's server count.
3. `/reminder set` → Other → your zone, 2 minutes ahead: the DM arrives at that minute (`reminders checked due=1 sent=1`), and nothing the next minute. Play today's `/daily`, then set it again 2 minutes ahead: no DM (`already_played=1`), and `last_sent_date` is your local date.
4. Remove the bot from the server and invite it again: the welcome embed in the system channel (`event: welcome sent`).
5. Ctrl+C (or `docker stop` on the image): `gateway: shutting down`, then the process exits by itself.

**Run on 2026-12-19, everything as expected after one fix:**
- Bot-list posts: the `dev_guild_id` condition in `botListPosters` was added during this run and checked: every later start logged `bot-list posts off: commands are registered to a dev guild` and posted nothing.
- Daily scramble: the first start's call was cut off by the stop (no row); the second created 2026-12-19 2.7 s after READY; a restart logged `already there` 5 ms after READY, one row.
- Status: "Watching /scramble for 1 servers" (READY: `guilds=1`).
- Reminders (main account, America/Chicago): set for 01:30, `01:30:00.678 reminders checked due=1 sent=1`, the DM received, no line at 01:31 or 01:32; then today's daily confirmed (9.37 s) and the reminder set for 01:33: `due=1 sent=0 already_played=1`, `last_sent_date` 2026-12-19. Local and UTC dates were the same day, so 14.11's evening case wasn't hit live (unit-tested).
- Welcome: after a re-invite, `event: joined guild … name=test`, then `event: welcome sent` 340 ms later; the owner saw the embed in the system channel. The fallback channel wasn't tried live (unit-tested).
- Shutdown: Ctrl+C in the owner's terminal: `gateway: shutting down`, then the process exited by itself, none left running. Not checked: a real SIGTERM (`docker stop`), which goes through the same `signal.NotifyContext`; a job interrupted mid-run (unit-tested).

## Not built

- **A guild joined while the bot is off, or while a shard identifies again,** gets no welcome: it arrives in READY's list (`onReady` clears and refills the set), not as a join.
- **The daily scramble's midnight run** wasn't watched in the live check (00:00 UTC is 18:00 in Chicago); it was seen later in production, at 00:00:33 UTC on 2026-12-22. `DailyUTC` and the retry are unit-tested.

## Review fixes

A `/code-review` (xhigh) of phase 6 before its commit (`5b50c01`) reported five items. Each was checked against the code and Python's `bot.py`: all five were RISKs in edge cases, none a BUG in normal operation, two of them (3, 5) the same in Python. The owner asked for all five to be fixed (2026-12-19, after the commit), then reshaped the reminder fixes: **mark after the DM**, and no compare-and-mark (#3 below). Each fix that stayed changes behaviour and has a regression test. Keep them in mind before changing `DispatchReminders`, `MarkReminderSent`, `Client.Do`'s 429 handling or the gateway's join detection.

| # | Risk | Fix | Test |
|---|---|---|---|
| 1 | **A rate-limited DM was lost for the day**: marked, then 10 s for the DM, and a 429 asking for longer failed it; while the limit lasted, every later DM of the check failed too, 10 s each | `Client.Do` returns a 429 at once when the wait wouldn't fit before the deadline; `APIError` matches `usecase.ErrRateLimited`. The mark now comes after the DM, and a rate-limited one isn't marked; the check stops. A timed-out DM is marked (it may have gone out) and stops the check too | `TestDispatchRemindersRateLimited`, `TestDispatchRemindersMessageTimesOut`, `TestServiceSendDMRateLimited`, `TestDoReturns429WhenWaitOutlastsDeadline` |
| 2 | **An undecodable READY made every fill-in GUILD_CREATE a join**, so with several shards the welcome would post in every guild of the failed shard | Joins only after the session's READY filled the set (`session.guildsKnown`) | `TestGuildCreateAfterUndecodableReadyIsNotAJoin` |
| 3 | **The mark was unconditional**: a `/reminder disable` between the check's read and the mark still got the DM | **Not a bug, by the owner's rule:** a reminder due when the check read it is sent and marked, even if turned off or moved a moment later. A compare-and-mark was built, then removed at the owner's request ("it's confusing that mark reminder don't always mark") | — |
| 4 | **A shutdown during the mark could lose the reminder**: pgx can report a cancel after PostgreSQL committed, and the loop broke without sending. With the mark after the DM, a cut-off mark would instead send the DM again after the restart | A started reminder (read, DM, mark) runs under its own context that shutdown doesn't cancel (15 s); shutdown is checked only before the next one starts | `TestDispatchRemindersShutdownDuringMark` |
| 5 | **Reminders due at 00:00 UTC went out before that day's scramble existed**, and `/daily` answered "not generated yet" | Due reminders wait, unmarked (`Deferred`), while today's challenge isn't written | `TestDispatchRemindersWaitForTodaysChallenge` |

The review also named two processes both sending (risk 3), ruled out by the one-replica rule.
