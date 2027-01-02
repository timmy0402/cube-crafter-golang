# Discord gateway

The bot uses its own websocket client for Discord's gateway instead of a Discord library (see CLAUDE.md). It lives in `app/adapter/discord/gateway`. It opens one connection per shard, keeps each connection alive, and passes every dispatch event (op 0) to a handler function. It knows nothing about commands or routing.

Fixed choices: API v10, JSON encoding, no compression, `github.com/coder/websocket`, `GUILDS` intent only, every shard in one process (one replica).

Reference: <https://docs.discord.com/developers/events/gateway>

## Files

| File | Contents |
|---|---|
| `opcodes.go` | Opcode constants, `Intents`, `IntentGuilds`, and `APIVersion`, the single source of the API version (the REST client's base URL uses it too). Package doc. |
| `payload.go` | Wire types, named for direction: sent ones end in `Request` (`payloadRequest`, `identifyRequest`, `resumeRequest`), received ones in `Response` (`payloadResponse`, `helloResponse`, `readyResponse`, `guildResponse`). Also the public `PresenceRequest`, `ActivityRequest`, `Status`, `ActivityType` and `Event`. |
| `close.go` | Discord close codes, `classifyClose` / `classify` (what to do after a disconnect), and the exported `*CloseError`. |
| `limiter.go` | `sendLimiter` (120 sends per 60 s per connection), `identifyLimiter` (one Identify per 5 s per rate-limit key), `identifyBudget` (the daily Identify count), and `sleep`. Each type locks itself. |
| `shard.go` | One shard: the reconnect loop, plus `connection` (Hello, heartbeat, Identify/Resume, read loop, sending). |
| `manager.go` | Public entry point: `Manager`, `Options`, `BotInfo`, `Handler`, startup in batches, shutdown, presence, guild count, and the wait for the daily Identify budget. |

REST support is in the parent package `app/adapter/discord`:

- `apiclient.go`: `Client` only makes API calls and returns the raw `*http.Response`, for example `GetGatewayBot(ctx)`. `Do` adds the `Authorization: Bot …` and `User-Agent: DiscordBot (…)` headers. There is no up-front rate limiter: `X-RateLimit-*` headers are ignored. A 429 waits `retry_after` from the body, or the `Retry-After` header if the body has none (Cloudflare), then the request is sent again, up to 3 times, after which the 429 response is returned. A wait that would outlast the request's deadline isn't started: the 429 is returned at once, its body readable, so the caller (a reminder DM, with 10 s) learns it was rate limited, not that it timed out. The wait is per request: a global 429 does not hold back other requests.
- `service.go`: `Service` wraps `Client`. It checks the status with `checkStatus`, decodes the body and converts it to bot types. `Service.GatewayBot` implements `gateway.BotInfoSource`. `RespondInteraction` (the interaction callback), `EditOriginalResponse` (the edit after a deferral) and `SendFollowup` (another message after the reply), which together implement `endpoints.Responder`, and `RegisterCommands` (bulk overwrite, guild or global) serve the router. `GuildMemberIDs` (paging `GET /guilds/{guild}/members`) and `GuildName` serve `/leaderboard`, through `MemberCache` (`member_cache.go`, see router.md "Server members"). Errors name the route with placeholders, so an interaction token never reaches a log.
- `interaction.go`, `message.go`, `command.go`: `DecodeInteraction` turns an `INTERACTION_CREATE` event's `Data` into an `Interaction`; the `…Request` types are the callback body, embeds and command definitions.

Dependencies only point toward `gateway`. `discord` imports `gateway` for `BotInfo`, and `gateway` never imports `discord`.

## Public API

```go
gw := gateway.NewManager(gateway.Options{
    Token:    cfg.Discord.Token,
    Intents:  gateway.IntentGuilds,
    Info:     discord.NewService(discord.NewClient(httpClient, token)), // GET /gateway/bot
    Handler:  router.HandleEvent, // endpoints.Router: answers INTERACTION_CREATE, ignores the rest
    Logger:   logger,
    Presence: &gateway.PresenceRequest{Status: gateway.StatusOnline, Activities: []gateway.ActivityRequest{{Name: "/scramble"}}},
    // ShardCount: 0 uses Discord's recommended count
    // ShutdownGrace: 0 means 10 s
})
err := gw.Run(ctx) // blocks until ctx is cancelled or a fatal close
```

| Method | Behavior |
|---|---|
| `Run(ctx) error` | Connects every shard and keeps it connected. Returns `nil` after a clean shutdown, or a `*CloseError` when Discord closes a shard for good. Can be called only once. |
| `UpdatePresence(ctx, p) error` | Sends op 3 on every shard that is currently connected, and stores `p` for later Identifies. |
| `Ready() <-chan struct{}` | Closed once every shard has received its first READY. Background jobs should wait on this. |
| `GuildCount() int` | Guilds across all shards, tracked from READY, GUILD_CREATE and GUILD_DELETE. During a re-identify it keeps the last known count until READY replaces it. |
| `UserID() int64` | The bot's own user ID, from READY's `user.id`; 0 before the first READY. The welcome message needs it (`jobs.md`). |

### Events

`Event{Shard, Seq, Type, Data, Joined}`. `Type` is the dispatch name (`"INTERACTION_CREATE"`, `"GUILD_CREATE"`, …) and `Data` is the raw `d` as a `jsontext.Value`. The handler decodes `Data` itself. `Joined` is true on a GUILD_CREATE for a guild the shard's set didn't hold: the bot was just added to it. It is only ever true once the session's READY has filled the set (`session.guildsKnown`, set in `onReady`, cleared by `resetSession`, kept across a resume): after a READY that doesn't decode, the set lacks the session's guilds, and every fill-in GUILD_CREATE would otherwise look like a join. READY puts every guild in the set and an outage's GUILD_DELETE (`unavailable: true`) keeps it there, so the GUILD_CREATEs that fill in READY's guilds or end an outage aren't joins, while a re-invite after a removal is. Discord's docs list the three reasons for a GUILD_CREATE but give no flag for a join, so this rule is ours (`trackGuild`).

- Every dispatch is passed to the handler, READY and RESUMED included.
- Each event runs on its own goroutine. A slow handler therefore can't hold up the read loop, which would otherwise miss heartbeat ACKs and wrongly treat the connection as dead.
- The handler's context is **not** cancelled on shutdown, so it can finish replying to an interaction. Handlers set their own timeouts.
- A panic in a handler is recovered and logged with its stack trace.
- Events can arrive out of order across goroutines. The guild set and sequence number are updated in order on the read loop, before the handler runs.

## Connection lifecycle

```
GET /gateway/bot            → URL, recommended shards, session_start_limit
dial  {url}?v=10&encoding=json
  ← op 10 Hello              heartbeat_interval
  → op 1  Heartbeat          first at interval × random(0,1), then every interval; d = last seq or null
  → op 2  Identify           token, intents, shard [id, count], properties, presence
  ← op 0  READY              stores session_id, resume_gateway_url, guilds
  ← op 0  …                  stores s, passes the event to the Handler
  ← op 11 Heartbeat ACK      none since the last beat → zombie → drop and resume
  ← op 1  Heartbeat request  beat immediately; the next beat comes a full interval later
  ← op 7  Reconnect          drop and resume
  ← op 9  Invalid Session    d=true → resume, d=false → Identify again
resume: dial {resume_gateway_url}?v=10&encoding=json, send op 6 Resume {token, session_id, seq}
```

### What happens after a disconnect

| Cause | Action |
|---|---|
| op 7, missed ACK, op 9 `d=true` | Resume |
| Network error or no close code | Resume |
| Close 4000–4003, 4005, 4008, 1000/1001 sent by Discord, anything else not listed | Resume. If Discord has ended the session anyway, it answers with op 9 `d=false` and the shard identifies again. |
| op 9 `d=false`, close 4007, 4009 | Drop the session and Identify again after 1–5 s |
| Close 4004, 4010, 4011, 4012, 4013, 4014 | Fatal: `Run` returns `*CloseError` and the bot exits, even if the close arrives during shutdown |

- **Retry delays.** Retries back off from 1 s to 60 s with a random factor. The delay resets once a connection reaches READY or RESUMED.
- **How the client disconnects.** For every reason except shutdown, it drops the TCP connection without sending a close frame (`CloseNow`). Discord keeps the session alive for a few minutes after that, so it can be resumed.
- **Who owns the session.** The shard's run goroutine is also its read loop, so `shard.session` (session ID and resume URL) is read and written by that goroutine only and has no lock. Each connection is handed a copy to resume with. `shard.mu` guards only `conn` and `guilds`, which `UpdatePresence` and `GuildCount` read from other goroutines.
- **Dial failures.** After 3 dials in a row fail, a resume falls back to a fresh Identify. On the Identify path, the gateway URL is fetched again from `/gateway/bot`.

## Limits

| Limit | How it's handled |
|---|---|
| 4096 bytes per sent payload | `send` rejects anything larger with `ErrPayloadTooLarge` before writing. Discord would close with 4002. |
| 120 sends per 60 s per connection | `sendLimiter` keeps the last 5 slots for heartbeats. |
| `max_concurrency` Identifies per 5 s | `identifyLimiter` keys each shard by `shard_id % max_concurrency`. The wait happens after Hello, right before Identify is sent. The handshake runs beside the read loop, so heartbeat ACKs and op 1 requests are handled during the wait. At startup, shards start in groups of `max_concurrency`, in ID order. The next group starts once every shard in the current one has sent Identify. |
| 1000 Identifies per day | `session_start_limit.remaining` is counted down locally. Before dialing to identify, `Manager.waitIdentifyBudget` waits until one is left. At zero it waits for the reset (at least 30 s), then fetches the limit again, with no connection open. `identifyBudget.take` spends one right before Identify is sent, so a connection that fails before identifying spends nothing. Hitting Discord's real limit gets the bot token reset, so waiting is the only safe option. Resumes don't count. |
| Size of a received message | `SetReadLimit(32 MiB)`. coder/websocket's 32 KiB default is too small for READY or a large GUILD_CREATE. |

## Shutdown

When `Run`'s ctx is cancelled (SIGINT/SIGTERM in `cmd/main.go`):

1. New events are dropped: `handlerGroup` is closed, and it refuses to start a handler from then on. Closing and starting share one lock, so no handler can slip in after the wait in step 2 has begun.
2. Running handlers get up to `ShutdownGrace` (default 10 s; `cmd/main.go` sets **20 s**) to finish. Connections stay up and keep heartbeating meanwhile. The bot's 20 s plus step 3, whose writes can take up to 10 s, makes 30 s at most; the deploy stops the container with `docker stop -t 35`, so Docker's SIGKILL comes only after that (`deploy/lightsail/deploy.sh`; Docker's default of 10 s would cut the grace short). At 15 s (`callCutoff`), `cmd/main.go` calls `scrambler.Client.Stop` and `discord.MemberCache.Stop`, so a command still waiting on the Scrambler answers "Failed to retrieve scramble", and a `/leaderboard` still paging members answers `CommandFailed`, before the grace ends (see scrambler.md, and router.md "Server members"). The level role check, which runs on a handler's goroutine after its reply, stops at the signal instead, once the server it is working on is done (at most 10 s, level-roles.md).
3. Every connection closes with **1000**. This ends the session, so the bot goes offline right away instead of after a timeout.
4. `Run` returns once every shard has stopped. If Discord closed a shard for good (4004, 4010–4014) at any point during shutdown, `Run` returns that `*CloseError` instead of `nil`.

Contexts:

- No connection-scoped context is ever passed to `Read`, because coder/websocket would close the connection abruptly when it ends. Reads are unblocked by closing the connection.
- Writes get their own 10 s timeout, so an aborted write can't cut off the close handshake.

## Logs

Logs to expect at Info level (each line carries `shard=N`):

- `gateway: session start limit`: once at boot, with total / remaining / reset_after / max_concurrency
- `gateway: identifying` → `gateway: ready guilds=N` → `gateway: all shards ready`
- `gateway: resuming` → `gateway: resumed`
- `gateway: connection lost, reconnecting` (with `err` and `resume`)
- `gateway: heartbeat not acknowledged, reconnecting` (Warn)
- `gateway: session invalidated, identifying again` (Warn)
- `gateway: daily identify limit reached, waiting for the reset` (Warn)
- `gateway: shutting down`, or `gateway: shard closed for good, shutting down` (Error)

## Testing

```sh
go test -race ./app/adapter/discord/...   # -race on Windows needs cgo + gcc (msys64 ucrt64)
```

| File | Covers |
|---|---|
| `close_test.go` | Close-code and error classification, `CloseError` |
| `limiter_test.go` | Send window with reserved heartbeat slots, Identify spacing per key, spending the daily Identify budget, `sleep` |
| `shard_test.go` | Identify, dispatch and heartbeat; `Event.Joined` for each GUILD_CREATE case (filling in, a join, an outage and its end, a removal and a re-invite) and READY's user ID, and no join after a READY that doesn't decode; null heartbeat; op 1, and op 1 restarting the interval; op 7; missed ACK; op 9; fatal and retryable close codes; heartbeats read during the Identify wait; Identify budget awaited before dialing; payload size; `connectURL` |
| `manager_test.go` | Shutdown order (handlers finish, then 1000), fatal close during shutdown, guild count (including through a re-identify), startup in groups with `Ready()`, `UpdatePresence`, Identify budget, required options |
| `mock_test.go` | Shared helpers only, no tests |

`mock_test.go` has these helpers:

- `fakeGateway`: an `httptest` websocket server that plays Discord's side. `accept()` returns each connection the client opens.
- `fakeConn`: sends payloads with `hello`, `dispatch`, `ready` (whose `user.id` is `testBotUserID`) and `op`, and receives them with `expect` and `waitBeat`. It ACKs heartbeats automatically while `autoAck` is set.
- `startManager(t, fg, setup)`: runs a `Manager` against the fake server, with `testTimings()` (millisecond delays, and no random early first heartbeat). `setup` can change `Options`, the fake `/gateway/bot` answer and the timings. The returned harness has `stop()` (cancel `Run` and return its error) and `wait()` (wait for `Run` to return by itself).
- `waitFor(t, what, cond)`: polls `cond` until it holds, or fails after the test timeout.

The `discord` package tests (`apiclient_test.go`, `service_test.go`) point the real `apiURL` at an `httptest` server through a URL-rewriting `RoundTripper`.

### Live check

Requires `config.yaml` with a test bot token.

1. `go run ./cmd`: the logs show the session start limit, then identifying, then ready, and the bot appears online, playing `/scramble`.
2. Turn off the network for longer than one heartbeat interval (about 41 s), then turn it back on. The logs show `heartbeat not acknowledged`, then `resuming` and `resumed`, with no new `identifying`.
3. Ctrl+C: running handlers finish, the close code is 1000, the process exits 0, and the bot goes offline right away.

## Not built yet

The status rotation (op 3 every 15 min through `UpdatePresence`) and the jobs that start after `Ready()` are built in phase 6 (`jobs.md`). `UpdatePresence` skips a shard between connections: a shard that identifies again sends the stored presence in Identify, but a resume sends none, so that shard shows the new presence from the next update. Not built:

- Transport compression (`zlib-stream` / `zstd-stream`) and ETF encoding. Neither is planned.
- Heartbeat latency reporting.