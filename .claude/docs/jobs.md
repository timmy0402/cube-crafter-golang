# Background jobs and the welcome message

The bot does four things on a schedule, none started by a user: it writes the daily challenge, sends daily reminders, rotates its status, and posts its server count to two bot lists. It also posts a welcome embed when it is added to a server. Built in phase 6 (Build Plan 8, 10).

Fixed choices: the jobs start once every shard is READY and stop at shutdown; each runs once at start, then on its schedule; runs of one job never overlap; the schedule code (`app/platform/scheduler`) knows nothing about what a job does; every user-visible string is in `embed/`.

References:
- <https://docs.discord.com/developers/resources/user> (Create DM), `resources/message` (Create Message), `topics/opcodes-and-status-codes` (JSON error codes)
- <https://docs.discord.com/developers/events/gateway-events> (Guild Create, Ready, the Activity types), `topics/permissions` (Permission Overwrites)
- <https://docs.top.gg/api/v1/projects> (metrics), <https://docs.discordbotlist.com/bot-statistics>

## Files

| File | Contents |
|---|---|
| `app/platform/scheduler/scheduler.go` | `Job{Name, Next, Retry, Run}`, `Every(d)`, `DailyUTC(h, m)`, `Runner` (`Start`, `StartWhen`, `Wait`). Standard library only. |
| `app/usecase/generate_daily.go` | `GenerateDailyScramble`, `GenerateDailyResult{Date, Created}`. |
| `app/usecase/dispatch_reminders.go` | `DispatchReminders`, `DispatchResult`, `reminderSendLimit` (10 s). |
| `app/usecase/ports.go` | `Notifier` (`RemindDaily`) and `ErrRecipientUnreachable`. |
| `app/endpoints/job/` | `job.go` (`Deps`, `All`, the interfaces `DailyScramble`, `Reminders`, `Gateway`, `StatsPoster`), `daily_scramble.go`, `reminders.go` (also `DMReminder`, the `Notifier`, and `DMSender`), `presence.go`, `botlists.go`. |
| `app/endpoints/event/welcome.go` | `Welcome` (the `endpoints.GuildJoinHandler`), `welcomeChannel`, `MessageSender`, `BotUser`. |
| `app/endpoints/embed/jobs.go`, `welcome.go` | `DailyReminderDM`, `Statuses(servers)`, `Welcome()`. |
| `app/adapter/discord/` | `SendDM`, `SendMessage` and `*APIError` (`service.go`), `CreateDM`, `CreateMessage` (`apiclient.go`), `channel.go`, `guild.go` (`DecodeGuildCreate`), `permissions.go` (`ChannelPermissions`). |
| `app/adapter/discord/gateway/` | `Event.Joined`, `Manager.UserID()` (see `gateway.md`). |
| `app/adapter/topgg/client.go`, `app/adapter/botlist/client.go` | `PostStats(ctx, guilds)` for each list. |
| `cmd/main.go` | The wiring, and `botListPosters`. |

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

## The four jobs

| Job | Schedule | Retry | Does |
|---|---|---|---|
| `daily-scramble` | at start, then 00:00 UTC | 5 min | `GenerateDailyScramble`: if today's (UTC) challenge exists, nothing, without asking the Scrambler; else a 3x3 scramble with its picture, inserted with `ON CONFLICT DO NOTHING`. Logs `job: daily scramble created` or `… already there` with the date. |
| `reminders` | at start, then each minute | — | `DispatchReminders` (below). Logs `job: reminders checked due=… sent=… already_played=… unreachable=… failed=…` only when one was due; each failure at Warn; an unparsable stored schedule once per process. |
| `presence` | at start, then every 15 min | — | The next of `embed.Statuses(GuildCount())` through `UpdatePresence` (op 3 on every shard): Watching "/scramble for N servers", Competing "/daily", Watching "Begging for review on https://top.gg/bot/…". Not logged. |
| `topgg`, `botlist` | at start, then hourly | — | `PostStats(GuildCount())`. Only in production (below). Logs `job: server count posted list=… servers=…`. |

There is no guild-count job: `gateway.Manager.GuildCount()` is live (READY, GUILD_CREATE, GUILD_DELETE), and the presence and bot-list jobs read it when they run. There is no database keep-alive either: `pgxpool`'s health check does that.

### Daily reminders

`DispatchReminders.Execute` reads every active reminder (`ActiveDailyReminders`, one query), then for each one that `Schedule.IsDue(now, LastSent)`:

```mermaid
flowchart TD
    A["A due reminder"] --> B["GetDailySolve on<br/>challenge.DateFor(now)"]
    B -->|"read failed"| F1["Failed, not marked<br/>the next minute tries again"]
    B -->|"read worked"| C["MarkReminderSent<br/>Schedule.LocalDate(now)"]
    C -->|"mark failed"| F2["Failed, no DM<br/>the next minute tries again"]
    C -->|"marked"| D{"Entered today's<br/>challenge?"}
    D -->|"yes"| P["AlreadyPlayed, no DM"]
    D -->|"no"| E["Notifier.RemindDaily<br/>10 s, not cut by shutdown"]
    E -->|"ok"| S["Sent"]
    E -->|"code 50007 or 50278"| U["Unreachable"]
    E -->|"other error"| F3["Failed, marked<br/>waits for tomorrow"]
```

- **Which daily counts as played** is the UTC challenge (`challenge.DateFor(now)`), the one the DM asks the user to play: Build Plan 14.11, decided by the owner on 2026-12-19. Python checked the user's local date, which differs from the challenge date in the evening west of UTC (20:00 in Los Angeles is already the next UTC day).
- **Marked before the message.** A failed mark sends nothing and the next minute tries again, so a reminder is never sent twice. Python sent first, then marked: when its mark failed, it sent the DM again every minute. When the message itself fails, both skip the day.
- **The day stored is the user's local date** (`daily_reminders.last_sent_date`), so a reminder fires once per local day (see CLAUDE.md, data conventions).
- **Shutdown** stops the loop between reminders; the ones not reached wait for the next check. A message already started isn't cut short (its reminder is marked), but has 10 s at most.
- **The message** is `embed.DailyReminderDM`, Python's words, sent by `job.DMReminder` through `discord.Service.SendDM`: `POST /users/@me/channels` with `recipient_id` (Discord returns the DM channel, the existing one if open), then `POST /channels/{id}/messages`. A 403 with code 50007 ("Cannot send messages to this user") or 50278 (no mutual guilds) wraps `usecase.ErrRecipientUnreachable` and counts as `Unreachable`. Discord warns that opening many DMs quickly can get a bot rate limited; these are opt-in, one per user per day, and every call goes through `Client.Do`'s 429 retry.

### The bot-list posts

- **Only in production.** `botListPosters` in `cmd/main.go` returns a poster only when its token is set **and** `discord.dev_guild_id` is empty (commands registered globally, as only production does); otherwise it logs `bot-list posts off: commands are registered to a dev guild` or `… no topgg or botlist token`. The second condition was added after the first live start on 2026-12-19: the dev config held both tokens, and the Top.gg post went through with the test bot's count of 1, because Top.gg's v1 API knows the bot by its token alone. DiscordBotList refused (its URL carries the test bot's application ID: `404 Bot does not exist`).
- **Top.gg** uses its **v1** API, the owner's choice: `PATCH https://top.gg/api/v1/projects/@me/metrics`, `Authorization: Bearer <token>`, `{"server_count": N}`, 204. A legacy v0 token (Python's, raw in `Authorization` on `POST /api/bots/{id}/stats`) is refused by v1, so production needs a v1 project token in `topgg.token` before cutover.
- **DiscordBotList:** `POST https://discordbotlist.com/api/v1/bots/{app id}/stats`, `Authorization: <token>`, `{"guilds": N}`, as Python sent.
- Errors name the route (`PATCH /api/v1/projects/@me/metrics`, `POST /api/v1/bots/{id}/stats`), never the token. Each post has a 10 s HTTP timeout.

## The welcome message

When the bot is added to a server, it posts `embed.Welcome()` ("Welcome to Cube Crafter", Python's text) once.

- **Telling a join apart.** Discord sends GUILD_CREATE for three reasons (docs): to fill in each guild READY listed as unavailable, when a guild comes back from an outage, and when the bot joins one. The docs give no flag for the third. The shard keeps a guild set that READY fills with every guild, and an outage's GUILD_DELETE (`unavailable: true`) doesn't remove from it, so `Event.Joined` is true only for a GUILD_CREATE whose guild isn't in the set (`trackGuild`). A kick (a GUILD_DELETE without `unavailable`) removes the guild, so a later re-invite is a join. A guild joined while the shard had to identify again arrives in the new READY and gets no welcome.
- **Routing.** `Router.HandleEvent` passes a joined GUILD_CREATE, decoded by `discord.DecodeGuildCreate`, to the handler set with `OnGuildJoin`, under a 30 s timeout.
- **Where.** `welcomeChannel` takes the system channel if the bot has VIEW_CHANNEL, SEND_MESSAGES and EMBED_LINKS there, otherwise the first text or announcement channel, by position then ID (the order Discord lists them), where it has all three. Python checked only SEND_MESSAGES for the system channel and SEND_MESSAGES + EMBED_LINKS for the others; Discord's docs require only SEND_MESSAGES to post, so EMBED_LINKS is Python's rule, kept for both. Nowhere to post logs `event: no channel to post the welcome in` at Info; a 403 from Discord logs `event: welcome refused` at Info, as Python did; any other failure logs at Warn.
- **Permissions** (`GuildCreate.ChannelPermissions`) follow Discord's "Permission Overwrites": the owner may do everything; otherwise @everyone's role (it has the guild's ID) and each of the member's roles are joined, ADMINISTRATOR allows everything, then the channel's @everyone overwrite, the member's roles' overwrites together, and the member's own overwrite apply in turn, each removing its denied bits before adding its allowed ones. Bit sets arrive as strings.
- **The bot's own roles** come from the event: without the presences intent, which the bot doesn't request, GUILD_CREATE's `members` holds "only your bot and users in voice channels" (Discord). The bot's user ID is READY's `user.id` (`Manager.UserID()`). If the bot's member is missing anyway, the handler logs a Warn and posts nothing.

## Wiring and shutdown

```go
gw := gateway.NewManager(options)
router.OnGuildJoin(event.Welcome(discordService, gw, logger))

jobsCtx, stopJobs := context.WithCancel(ctx) // ctx ends at SIGTERM or Ctrl+C
topggStats, botlistStats := botListPosters(cfg, appID, devGuildID, logger)
jobs := scheduler.NewRunner(logger)
jobs.StartWhen(jobsCtx, gw.Ready(), job.All(job.Deps{
    DailyScramble: usecase.NewGenerateDailyScramble(db, scrambles, clock),
    Reminders:     usecase.NewDispatchReminders(db, db, job.DMReminder{Sender: discordService}, clock),
    Gateway:       gw,
    TopGG:         topggStats, // nil: no job
    BotList:       botlistStats,
    Log:           logger,
})...)
err = gw.Run(ctx)
stopJobs()  // also when the gateway stops for good, without a signal
jobs.Wait() // before the pool closes
```

At SIGTERM the jobs stop while the gateway drains its handlers. Nothing in a job outlasts the 20 s grace: a daily scramble waiting on the Scrambler is cut at 15 s (`callCutoff`, `scrambler.Client.Stop`), a reminder's message has 10 s, a bot-list post 10 s, and everything else ends with its context.

## Compared with the Python bot

`bot.py`: `daily_scramble_task`, `check_and_generate_daily_scramble`, `daily_reminder_task`, `_send_reminder_dm`, `rotate_status`, `get_servers_count`, `update_topgg`, `update_discordbotlist`, `keep_database_alive`, `on_guild_join`.

- **Kept:** the three statuses (rotation every 15 min), the reminder DM's text, the welcome embed's text and channel order, the daily scramble at 00:00 UTC and at start, best-effort DMs (a refusal is logged, the reminder still marked).
- **Changed:** the daily scramble retries every 5 min after a failure (Python waited for the next midnight or `on_ready`, so a Scrambler outage at midnight meant no daily that day); a reminder is marked before it is sent; the played check uses the UTC challenge date (14.11); the Competing status's name is `/daily` (Python's "Competing in /daily" displayed as "Competing in Competing in /daily"); the server count comes from the gateway (Python's REST call always used the production token, wrong in dev, Build Plan 12.6); the bot-list posts are really production-only (Python's docstrings said so, its code didn't); Top.gg's v1 API; EMBED_LINKS checked on the system channel too.
- **Dropped:** the guild-count job and the database keep-alive (above).

## Logs

At Info: `bot-list posts off: …` once at boot (in development), `job: daily scramble created|already there date=…`, `job: reminders checked …` when one was due, `job: server count posted list=… servers=…`, `event: joined guild guild=… name=…`, `event: welcome sent|refused …`, `event: no channel to post the welcome in`.

At Warn: `scheduler: job failed job=… err=… next=…` (any failed run, with its next try), `job: reminder failed err=reminder N: …`, `job: reminder skipped: its stored time or zone doesn't parse reminder=N` (once per process), `event: welcome failed`, `event: the bot's member is missing from GUILD_CREATE, skipping welcome`. At Error: `endpoints: dropping guild join`.

## Testing

```sh
go test ./app/platform/scheduler/ ./app/usecase/ ./app/endpoints/job/ ./app/endpoints/event/ ./app/adapter/topgg/ ./app/adapter/botlist/ ./app/adapter/discord/...
```

No database test is new: the jobs use existing queries (`ActiveDailyReminders`, `MarkReminderSent`, `GetDailySolve`, `GetDailyScramble`, `InsertDailyScramble`), each already tested against PostgreSQL.

| File | Covers |
|---|---|
| `scheduler/scheduler_test.go` | `Every` and `DailyUTC` tables (on the boundary, another zone). In `synctest`'s fake time: a run at start then on each minute; failures retried every 5 min until one succeeds, then the next day; a retry capped by midnight; a 90 s run with a minute's interval never overlapping; a run in progress seeing shutdown and `Wait` returning; a panic retried; `StartWhen` running nothing before ready, and nothing if cancelled first. |
| `usecase/generate_daily_test.go` | Today's exists: the Scrambler isn't called; created for the UTC date (20:00 in UTC-8 is the next day) with a 3x3 scramble and picture; an insert that loses the race keeps the first; a Scrambler failure writes nothing. |
| `usecase/dispatch_reminders_test.go` | **The clock moved, not waited for:** a 20:00 Los Angeles reminder over two days fires once each local day, storing the local date though the UTC date is ahead; played on the UTC challenge date: marked, no DM; played only on the local date: sent (14.11); a failed mark sends nothing and leaves the reminder unmarked; unreachable counted apart from another failure, both marked; bad IDs passed through; shutdown stops before the next reminder without cutting the message in flight. Fakes `ActiveDailyReminders`, `MarkReminderSent`, `InsertDailyScramble` and `fakeNotifier` in `mock_test.go`. |
| `job/job_test.go`, `presence_test.go`, `reminders_test.go` | A bot-list job only for a list with a poster; the posted count is the gateway's; the status cycles through the three activities, online, then starts again; `DMReminder` sends Python's exact text to the user. |
| `event/welcome_test.go` | `welcomeChannel`: the system channel; refused there, the first channel by position where the bot may post (not a voice channel, not a later one); an announcement channel; no system channel; nowhere. `Welcome`: sent with the embed, a 403 logged at Info, another failure at Warn, nowhere to post, the bot's member missing. |
| `topgg/client_test.go`, `botlist/client_test.go` | Method, path, `Authorization` (Bearer for Top.gg, raw for DBL), JSON body; a 401's error names the route and leaves out the token. |
| `discord/...` | `SendDM`, `SendMessage`, `APIError`, `DecodeGuildCreate`, `ChannelPermissions` (router.md, Testing); `Event.Joined` for each GUILD_CREATE case and READY's user ID (`gateway/shard_test.go`, `TestGuildCreateJoined`). |

## Live check

Requires the test bot's `config.yaml` with `dev_guild_id` set (which also keeps the bot-list posts off), and `postgres18` with the dev data.

1. Start with no `daily_scrambles` row for today (UTC): the log shows `bot-list posts off: commands are registered to a dev guild`, `gateway: all shards ready`, then `job: daily scramble created date=…`, and `/daily` shows it. Restart: `job: daily scramble already there`, at once, and still one row.
2. The bot's status reads "Watching /scramble for N servers", N the test bot's server count.
3. `/reminder set` → Other → your zone, 2 minutes ahead: the DM arrives at that minute (`reminders checked due=1 sent=1`), and nothing the next minute. Play today's `/daily`, then set it again 2 minutes ahead: no DM (`already_played=1`), and `last_sent_date` is your local date.
4. Remove the bot from the server and invite it again: the welcome embed in the system channel (`event: welcome sent`).
5. Ctrl+C (or `docker stop` on the image): `gateway: shutting down`, then the process exits by itself.

**Run on 2026-12-19, everything as expected after one fix:**
- **The first start posted to Top.gg**: the dev config held the bot-list tokens, and the Top.gg v1 post (`server_count: 1`) succeeded, while DiscordBotList answered 404. The bot was stopped before the next post. The `dev_guild_id` condition in `botListPosters` was added and checked: every later start logged `bot-list posts off: commands are registered to a dev guild` and posted nothing. If that token is production's, the listing showed 1 server until the Python bot's next hourly post.
- Daily scramble: the first start's call was cut off by the stop (no row); the second created 2026-12-19 2.7 s after READY; a restart logged `already there` 5 ms after READY, one row.
- Status: "Watching /scramble for 1 servers" (READY: `guilds=1`).
- Reminders (main account, America/Chicago): set for 01:30, `01:30:00.678 reminders checked due=1 sent=1`, the DM received, no line at 01:31 or 01:32; then today's daily confirmed (9.37 s) and the reminder set for 01:33: `due=1 sent=0 already_played=1`, `last_sent_date` 2026-12-19. Local and UTC dates were the same day, so 14.11's evening case wasn't hit live (unit-tested).
- Welcome: after a re-invite, `event: joined guild … name=test`, then `event: welcome sent` 340 ms later; the owner saw the embed in the system channel. The fallback channel wasn't tried live (unit-tested).
- Shutdown: Ctrl+C in the owner's terminal: `gateway: shutting down`, then the process exited by itself, none left running. Not checked: a real SIGTERM (`docker stop`), which goes through the same `signal.NotifyContext`; a job interrupted mid-run (unit-tested).

## Not built

- **A guild joined while a shard identifies again** gets no welcome (it arrives in READY, not as a join).
- **The daily scramble's midnight run** wasn't watched live (00:00 UTC is 18:00 in Chicago); `DailyUTC` and the retry are unit-tested.
