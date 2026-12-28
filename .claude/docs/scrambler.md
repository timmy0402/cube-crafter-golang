# Scrambler and the scramble picture

`/scramble`, `/sessions`, `/train` and the daily scramble job (`jobs.md`) get their scrambles, and `/solve` its solutions, from the **Scrambler**: the [Cube Crafter API](https://github.com/timmy0402/cube-crafter-api), a separate project at `https://api.cubecrafter.app`, with its documentation at `/docs`. `app/adapter/scrambler` is its client. `/check` asks it whether a solution solves a scramble.

Until 2026-12-25 the Scrambler was an Azure Function with other routes, puzzle codes (`THREE`) and small pictures, which `app/adapter/imaging` enlarged. Both the old client and that package are gone; the git history has them.

## Files

| File | Contents |
|---|---|
| `app/usecase/ports.go` | `ScrambleSource` (`One`, `Many`), `Scramble{Text, Image}` (`Image` is the PNG in base64, as `challenge.Daily.Image` and the database hold it), `ErrScramblerUnavailable`. `TrainerSource` (`Case`) and `TrainerCase{ID, Scramble}`, for `/train`. |
| `app/usecase/get_trainer_case.go` | `GetTrainerCase` (passes `Case` through). |
| `app/usecase/solve_scramble.go` | `SolveScramble`: `puzzle.CleanMoves`, then `SolutionSource.Solution`. |
| `app/usecase/scramble.go` | `GetScramble` (passes `One` through) and `GetSessions` (calls `p.CheckSessions(n)` before `Many`). |
| `app/usecase/check_solution.go` | `CheckSolution`: cleans both texts (curly apostrophes, long dashes, a Square-1's spacing; usecase.md), then `Check` (the `SolutionChecker` port). |
| `app/domain/puzzle/puzzle.go` | `EventID()`: the WCA event ID (`333`, `minx`), which the API names puzzles by. `CheckSessions(n)`: `ErrNoSessions`, `ErrTooFewScrambles`, `ErrTooManyScrambles`. `MaxSessionsCap()` (10), the `count` option's maximum. |
| `app/adapter/scrambler/client.go` | `Client`, `NewClient`, `Timeout`, the typed `*Error`, `One`, `Many`, `Case`, `Solution`, the retry loop. |
| `app/platform/config/config.go` | `ScramblerConfig.URL()`: the API's address, from `scrambler.base_url` (config.md). |
| `app/endpoints/command/scramble.go`, `sessions.go`, `daily.go` | The commands (see router.md, Deferral). `pictureFile` (`command.go`) decodes the picture for upload. |

## The API

No key. The address is `scrambler.base_url`, or the public one when that is empty. The public one allows a client 60 requests a minute and 4 at once, then answers 429. A bot that can reach the API's container calls it directly, without those limits. The bot logs the address at start: `msg="scrambles come from" url=…`.

| Call | Response |
|---|---|
| `GET /v1/puzzles/{id}/scrambles?count=n` (1–25) | `{"puzzle", "scrambles": [{"scramble", "images": {"svg", "png"}}]}`. The images are links relative to the address. A megaminx `scramble` spans several lines. |
| `GET /v1/puzzles/{id}/image.png?scramble=…&width=…` | The PNG, drawn when asked for. The height follows from the puzzle's shape. |
| `GET /v1/trainer/{set}/scrambles?count=1[&case=T]` | `{"set", "scrambles": [{"case": {"id", "name"}, "scramble", "images"}]}`: a 3x3 scramble that leads to a case of `pll`, `oll` or `f2l`, a random one without `case`. The case is on the U face, and an F2L pair belongs in the front right slot. |
| `GET /v1/puzzles/{id}/solution?scramble=…` | `{"puzzle", "solution"}`. `solution` is `""` for a scramble that leaves the puzzle solved, such as `R R'`. Only 2x2, 3x3, pyraminx and skewb have a solver (`puzzle.HasSolver`); the scramble may have 1,000 characters. |
| `GET /v1/puzzles/{id}/check?scramble=…&solution=…` | `{"puzzle", "solved"}`, for every puzzle. A solved puzzle counts however it is held. The scramble may have 1,000 characters and the solution 5,000. |

Errors are `application/problem+json`, whose `detail` says what is wrong, except the 429, which is plain text. A 400 for a badly encoded address has no `detail`.

## The client

- **`One` sends two requests**: a scramble, then the picture at the link the answer gives. The link is used **as it is**, with `&width=` added. It holds the whole scramble, and a megaminx one has `++` and line breaks: a link built by hand easily asks for another scramble, since a bare `+` means a space.
- **`Many` sends one** and ignores the links.
- **`Case` sends two**, as `One` does: the trainer scramble, then its picture, a 3x3's. It never waits for a turn. Anything but one scramble with a case ID, or a case other than the one asked for (compared ignoring upper and lower case, as the API does), is a failure.
- **`Solution` sends one**, with the scramble escaped by `url.Values`. An empty solution is an answer; one with no `solution` field is a failure. It took 0.25–0.35 s on 2026-12-26, so nothing limits how many run at once.
- **`Check` sends one**, with both texts escaped by `url.Values`: a megaminx's bare `++` would arrive as two spaces. An answer without `solved` is a failure, not "not solved", which would tell the user that a right solution is wrong. It never waits for a turn, as `One` doesn't.
- **At most two calls of `Many` run at once** (`maxRunningMany`), for the whole bot, whoever they are for. A third waits for its turn, so its user sees "thinking…" for longer, and nobody is refused. The API works on 8 requests at a time on one CPU, and ten 4x4 scrambles take seconds, so eight large `/sessions` would otherwise make every `/scramble` fail for half a minute. `One` never waits. The wait doesn't count towards the timeout, and it ends when `ctx` is cancelled or at `Stop`. What it doesn't prevent: one user's many `/sessions` still hold up other people's `/sessions`. There is no limit per user.
- **Width:** 500 px, 250 for Square-1, whose picture is twice as high as it is wide (`pictureWidth`, `square1PictureWidth`). The bot sends the picture as it comes: 3–65 KB, with a transparent background.
- **Timeout 30 s per request** (`scrambler.Timeout`, set in `cmd/main.go`). The slowest request the bot sends, ten 4x4 scrambles, took 4–8 s alone and 12 s beside two others on 2026-12-25; the API runs on one CPU. Everything that asks for scrambles can wait: both commands defer, and `/daily` reads a stored one.
- **Retries:** five, after a 5xx or a failed connection, waiting 0.5, 1, 2, 4 and 8 s: 15.5 s in all. The API is one container, away whenever a new version of it is deployed: the old one finishes its running requests first (at most 20 s, usually well under one), then the new one starts (about 5 s on the PC), and without the waits each `/scramble` in that gap would fail. The price is a slower "Failed to retrieve scramble" when it is really down. The waits end early if `ctx` is cancelled. A 4xx (our request is wrong, or the public limit), a **timeout** (another wait as long), and an unusable answer are not retried. Each of `One`'s two requests has its own retries, so a failed picture doesn't throw the scramble away.
- **Errors** are a `*scrambler.Error{Route, Status, Err}`, such as `scrambler: GET /v1/puzzles/333/scrambles?count=1: 503 Service Unavailable: …`. `Unwrap` returns the cause **and** `usecase.ErrScramblerUnavailable`, so handlers match the sentinel with `errors.Is` while the log keeps the details. A picture's route leaves the scramble out.
- **Moves the API refuses** are not an outage. A call that sends moves a user gave goes through `getMoves`, which turns a 400 with a `detail` into `*usecase.MovesError{Detail}`. It doesn't match `ErrScramblerUnavailable`, and the handler shows the `detail` to the user ("… move 3, Q, is unknown or can't be done there"). A 400 without one stays a `*scrambler.Error`: our request was wrong, not the moves. `One`, `Many` and `Case` send no user's moves, so their 400s are always failures. The route such a call logs leaves the moves out.
- **An unusable answer is a failure.** There must be **exactly n scrambles, none blank** (only spaces counts as blank): fewer would give the user less than they asked for, and blank ones would make `/sessions` edit in a message of blank lines, which Discord would likely refuse as empty (not checked against Discord), leaving "thinking…" stuck. `One` also needs a link, and a picture that starts like a PNG: the daily job stores what it gets, so a bad picture would be shown in `/daily` all day, while a failure is tried again 5 minutes later.
- **An invalid puzzle** (no event ID) fails without a request.
- At most 1 MiB of a response is read.

### Shutdown: `Stop`

Handlers get a context that shutdown doesn't cancel, so their replies still go out (gateway.md, Shutdown). A Scrambler call can therefore outlive the gateway's `ShutdownGrace` (20 s) and leave a public "thinking…" that never resolves. `Client.Stop()` prevents that: it cuts short every call in flight and makes later calls fail at once, with an error that wraps `ErrStopped` and `usecase.ErrScramblerUnavailable`. `cmd/main.go` calls it **15 s** after SIGTERM (`callCutoff`, which also stops `/leaderboard`'s member fetches through `discord.MemberCache.Stop`; router.md, "Server members"), so the command still answers "Failed to retrieve scramble" with an edit, about 0.5 s, before the grace ends. `get` watches the stop with `context.AfterFunc` on a per-call `WithCancelCause` context, and errors carry the cause (`ErrStopped`, not a bare `context canceled`). The bot runs in Docker, stopped with `docker stop -t 35` (`deploy/lightsail/deploy.sh`), so the whole shutdown, at most 30 s, ends before the kill.

The handlers answer `ErrScramblerUnavailable` with `embed.ScrambleFailed` ("Failed to retrieve scramble. Please try again later."), public because it comes after the deferral, and return the error with it so the router logs it. `/check` does the same with `embed.CheckFailed`, privately, since it defers with `DeferPrivate`.

## Tests

```sh
go test ./app/adapter/scrambler/ ./app/usecase/ ./app/domain/puzzle/ ./app/endpoints/command/
```

| File | Covers |
|---|---|
| `scrambler/client_test.go` | `One`'s two requests for a real megaminx answer: the scramble in the picture's address is the one returned, `++` and line breaks included; Square-1's width; `Many` on a real answer, with no picture asked for; five 5xx then a success; a failed picture asked for again alone; giving up after 6 requests, with status, route and body in the error; a 400 sent once, and only `getMoves` turns one with a `detail` into a `*usecase.MovesError`; a failed connection retried; a timeout sent once, matched with `errors.Is(err, context.DeadlineExceeded)` because net/http returns either its "Client.Timeout exceeded" error or a bare "context deadline exceeded" depending on which fires first; cancelling during the backoff; every unusable answer, none sent again; `Case`'s two requests for a real answer, a random case asked for without `case`, and its unusable answers; an invalid puzzle sends nothing. In fake time (`testing/synctest`): two calls of `Many` run and a third waits, while `One` goes through; a waiting call ends with its context or at `Stop`, without a request. `Stop` cuts short a call waiting on a Scrambler that never answers; after `Stop`, `One` and `Many` fail with `ErrStopped` and send no request. `Solution`: the scramble arrives as given, `++` included; an empty solution succeeds, a missing or null one fails; a refused scramble is a `*MovesError`; an error's route leaves the scramble out. |
| `scrambler/client_test.go`, `TestCheck…` | A megaminx scramble and solution arrive as they were, `++` and line breaks included; solved and not solved; an answer without a usable `solved` is a failure whose route leaves the moves out; refused moves; an invalid puzzle sends nothing. |
| `scrambler/mock_test.go` | `fakeScrambler` (an `httptest` handler that records the requests), `testClient` with a 1 ms backoff. |
| `usecase/scramble_test.go` | Both use cases pass the source's answer and errors through; `GetSessions` refuses over the cap, zero and a puzzle it doesn't offer **without calling the source**. |
| `domain/puzzle/puzzle_test.go` | The event IDs; `CheckSessions` at and over each cap, zero, negative, not offered, invalid; `MaxSessionsCap`. |
| `command/scramble_test.go`, `daily_test.go` | The picture sent as decoded; one that can't be decoded fails the command, and leaves no timer. |

`testdata/scrambles_minx.json` and `scrambles_222.json` are real responses, saved on 2026-12-25, and `trainer_pll.json` one saved on 2026-12-26. No test calls the API.
