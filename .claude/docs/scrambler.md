# Scrambler and the scramble picture

`/scramble` and `/sessions` get their scrambles from the **Scrambler**, an Azure Function behind API Management. `app/adapter/scrambler` is its client, and `app/adapter/imaging` turns the picture it returns into the one the bot sends. The daily scramble job (phase 6, `jobs.md`) uses the same client, through `usecase.GenerateDailyScramble`: its 60 s timeout covers a cold start at midnight, and a failure is tried again every 5 minutes.

## Files

| File | Contents |
|---|---|
| `app/usecase/ports.go` | `ScrambleSource` (`One`, `Many`), `Scramble{Text, Image}` (`Image` is the base64 PNG, as `challenge.Daily.Image` stores it), `ErrScramblerUnavailable`. |
| `app/usecase/scramble.go` | `GetScramble` (passes `One` through) and `GetSessions` (calls `p.CheckSessions(n)` before `Many`). |
| `app/domain/puzzle/puzzle.go` | `CheckSessions(n)`: `ErrNoSessions`, `ErrTooFewScrambles`, `ErrTooManyScrambles`. `MaxSessionsCap()` (10), the `count` option's maximum. |
| `app/adapter/scrambler/client.go` | `Client`, `NewClient`, `Timeout`, the typed `*Error`, `One`, `Many`, the retry loop. |
| `app/adapter/imaging/imaging.go` | `Prepare(b64)`: decode, scale to 500×300, contrast ×2, encode. `raiseContrast`, `luma`. |
| `app/endpoints/command/scramble.go`, `sessions.go` | The two commands (see router.md, Deferral). |

## The API

Base URL `https://scrambler-api-apim.azure-api.net/scrambler-api`. No key.

| Call | Query | Response |
|---|---|---|
| `GET /GetScramble` | `puzzle` = `Puzzle.ScrambleCode()` (`THREE`, `PYRA`, …) | `{"puzzle", "scramble", "image"}`. `image` is a base64 **PNG** (RGBA, 130×98 for 3x3 up to 304×146 for megaminx). A megaminx `scramble` spans several lines. |
| `GET /GetRelay` | `puzzle`, `count` | `{"puzzle", "count", "scrambles": [...]}`, text only. |

`testdata/get_scramble.json` and `get_relay.json` are real responses, saved on 2026-12-13.

## The client

- **Timeout 60 s per request** (`scrambler.Timeout`, set in `cmd/main.go`). On 2026-12-13 the first call after a quiet spell took **26.9 s** (the Function starting) and the next ones 0.3–0.6 s. Build Plan 8 said 10 s, which would fail every cold start. Both commands defer, so the token's 15 minutes allow the wait.
- **Retries:** two, after a 5xx or a failed connection, waiting 250 ms then 500 ms. The waits end early if `ctx` is cancelled. A 4xx (our request is wrong), a **timeout** (another 60 s would double the wait), bad JSON and an empty answer are not retried.
- **Errors** are a `*scrambler.Error{Route, Status, Err}`, such as `scrambler: GET /GetScramble?puzzle=THREE: 503 Service Unavailable: …`. `Unwrap` returns the cause **and** `usecase.ErrScramblerUnavailable`, so handlers match the sentinel with `errors.Is` while the log keeps the details. The route holds no secret, so it is logged as it is.
- **An unusable answer is a failure.** `One` needs both a scramble and an image. `Many` needs **exactly n scrambles, none blank** (only spaces counts as blank): fewer would give the user less than they asked for, and blank ones would make `/sessions` edit in a message of blank lines, which Discord would likely refuse as empty (not checked against Discord), leaving "thinking…" stuck. Each is a `*scrambler.Error` with status 200, so the user sees "Failed to retrieve scramble" and the log says why. The Python bot sent whatever came back. Added 2026-12-13 after a review (finding 9).
- **An invalid puzzle** (no scramble code) fails without a request.
- At most 1 MiB of a response is read.

### Shutdown: `Stop`

Handlers get a context that shutdown doesn't cancel, so their replies still go out (gateway.md, Shutdown). A Scrambler call can therefore outlive the gateway's `ShutdownGrace` (20 s) and leave a public "thinking…" that never resolves. `Client.Stop()` prevents that: it cuts short every call in flight and makes later calls fail at once, with an error that wraps `ErrStopped` and `usecase.ErrScramblerUnavailable`. `cmd/main.go` calls it **15 s** after SIGTERM (`callCutoff`, which also stops `/leaderboard`'s member fetches through `discord.MemberCache.Stop`; router.md, "Server members"), so the command still answers "Failed to retrieve scramble" with an edit, about 0.5 s, before the grace ends. `get` watches the stop with `context.AfterFunc` on a per-call `WithCancelCause` context, and errors carry the cause (`ErrStopped`, not a bare `context canceled`). Added 2026-12-13 after a review, when the host was to be Azure Container Apps (SIGKILL 30 s after SIGTERM). The bot now runs in Docker on a Lightsail instance, stopped with `docker stop -t 35` (`deploy/lightsail/deploy.sh`), so the whole shutdown, at most 30 s, still ends before the kill.

The handlers answer `ErrScramblerUnavailable` with `embed.ScrambleFailed` ("Failed to retrieve scramble. Please try again later."), public because it comes after the deferral, and return the error with it so the router logs it.

## The picture

`imaging.Prepare` does what the Python bot's `process_scramble_image` does with Pillow:

1. Decode the base64 and the PNG.
2. **Scale to 500×300** with `golang.org/x/image/draw.CatmullRom`, Pillow's default bicubic for RGBA (a = −0.5). Two things match Pillow:
   - The scaling works in **premultiplied** colour (`image.RGBA`), as Pillow converts RGBA to RGBa to resize, so transparent pixels don't bleed.
   - It runs as **two passes, width then height, with an 8-bit image between them**. Pillow clips the first pass to 0–255 before the second. One `Scale` call keeps the overshoot at sharp edges, and that put 70 pixels of the 3x3 picture more than 16 levels off.
3. **Contrast ×2** on straight (non-premultiplied) colour: `mean` is the mean grey over every pixel, `(19595R + 38470G + 7471B + 0x8000) >> 16`, rounded half up, and each of R, G and B becomes `clamp(mean + 2·(c − mean))`. Alpha is unchanged. That is `ImageEnhance.Contrast(img).enhance(2)`: a blend toward a grey image whose alpha is the picture's own.
4. Encode as PNG.

The aspect ratio isn't kept (a 130×98 picture becomes 500×300), as in Python. A picture that can't be decoded fails `/scramble` with an error: it means the API changed.

## Tests

```sh
go test ./app/adapter/scrambler/ ./app/adapter/imaging/ ./app/usecase/ ./app/domain/puzzle/
```

| File | Covers |
|---|---|
| `scrambler/client_test.go` | Path and query of both calls; decoding the saved responses; 500, 503, 200 succeeds after 3 requests; three 502s fail after 3, with status, route and body in the error; a 400 sent once; a failed connection retried twice; a timeout sent once, matched with `errors.Is(err, context.DeadlineExceeded)` because net/http returns either its "Client.Timeout exceeded" error or a bare "context deadline exceeded" depending on which fires first (a check on the word "Timeout" failed about 1 run in 100); cancelling during the backoff; bad JSON, no scramble, no image; `Many` with no scrambles, fewer or more than asked, a blank one and one of only spaces, each sent once; an invalid puzzle sends nothing. `Stop` cuts short a call waiting on a Scrambler that never answers; after `Stop`, `One` and `Many` fail with `ErrStopped` and send no request. |
| `scrambler/mock_test.go` | `testClient`: the real URL, rewritten to an `httptest` server, with a 1 ms backoff. |
| `imaging/imaging_test.go` | **Golden test:** for THREE, PYRA, MEGA and CLOCK, `Prepare(src_<p>.png)` against `want_<p>.png`, comparing colours multiplied by alpha: every pixel within 8 levels and a mean difference of at most 0.5. Measured on 2026-12-13: at most 4 (7 for MEGA, 50 pixels), mean 0.06–0.24. Also: the output size, bad base64, not a PNG, and `raiseContrast` on four pixels. |
| `usecase/scramble_test.go` | Both use cases pass the source's answer and errors through; `GetSessions` refuses over the cap, zero and a puzzle it doesn't offer **without calling the source**. |
| `domain/puzzle/puzzle_test.go` | `CheckSessions` at and over each cap, zero, negative, not offered, invalid; `MaxSessionsCap`. |

**The reference pictures.** `testdata/src_<p>.png` are pictures the Scrambler returned. `testdata/want_<p>.png` were made from them by `testdata/make_want.py` with Pillow 12.1.0, the version in the Python bot's venv:

```sh
../cube-crafter/.venv/py312/Scripts/python.exe -P app/adapter/imaging/testdata/make_want.py
```

CI never runs Python: it compares against the committed PNGs, so the no-skip rule holds. Remake the `want` files only if the Pillow steps change.
