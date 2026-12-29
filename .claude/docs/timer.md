# The timer (`/stopwatch`, `/scramble`)

Built in phase 5, step 5.2. A timer is a message with buttons: Start, Stop and Cancel, then, once stopped, Confirm, +2, DNF and Delete. Its state lives in memory in `app/endpoints/session`; its buttons and their handlers are `app/endpoints/component/timer.go`; Confirm saves through `usecase.RecordSolve`.

Reference: the Python bot's `src/views/timer.py` (`TimerView`), and discord.py's `ui/view.py` for the timeout.

## Files

| File | Contents |
|---|---|
| `app/endpoints/session/session.go` | `Store` (`New`, `Get`, `Start`, `Stop`, `TogglePlus2`, `ToggleDNF`, `BeginSave`, `EndSave`, `Delete`, `Cancel`), `Timer`, `Click`, `State` (`Ready`, `Running`, `Review`, `Saving`), `IdleTimeout` (360 s), `RunningTimeout` (14 minutes), and the refusals `ErrGone`, `ErrNotOwner`, `ErrNotStarted`, `ErrStale`. Imports the domain only. |
| `app/endpoints/component/component.go` | `Route`, `Deps` (`Timers`, `RecordSolve`), `All` (every component route), the `RecordSolve` and `MessageEditor` interfaces, and the reply helpers `update` (type 7), `noComponents`, `acknowledge` (bare type 6), `ephemeral`. |
| `app/endpoints/component/timer.go` | `TimerButtons` (exported for the commands), `timerButtons`, `timerCustomID`, the seven routes, `confirm`, `refusal` (a store error → a reply) and `TimerExpired` (the timeout's edit). |
| `app/endpoints/command/stopwatch.go` | `/stopwatch [arg]` and `newTimer`, which `/scramble` also uses. |
| `app/endpoints/embed/timer.go` | Every timer string: `StopwatchPrompt`, `TimerTimedOut`, `TimerNotYours`, `TimerGone`, `TimerNotStarted`, `SaveFailed`; the embeds `TimerStarted`, `TimerReview`, `SolveCompleted` (`CompletedSolve`), `SolveDiscarded`, `TimerCancelled`, `DailyNotSaved`. |
| `app/usecase/record_solve.go` | `RecordSolve`, `RecordSolveInput`, `RecordSolveResult`, `NewBests`, `newBests`. |

`command` imports `component` for `TimerButtons` and `session` for the store; `component` never imports `command`. `cmd/main.go` builds one `session.Store` and hands it to both.

## States and clicks

Custom IDs are `timer/{id}/{action}`, `{id}` being 16 hex characters from `crypto/rand`. Each action is its own route.

| Click | From | To | Reply |
|---|---|---|---|
| Start | Ready | Running (`StartedAt = time.Now()`) | type 7: "Timer Started!", Start disabled |
| Stop | Running | Review (`solve.NewAttempt(time.Since(StartedAt), PenaltyNone)`) | type 7: "Review Result", the review buttons |
| +2 | Review | Review: +2 ⇄ none; a DNF becomes a +2 | type 7: the review |
| DNF | Review | Review: DNF ⇄ none; a +2 becomes a DNF | type 7: the review |
| Confirm | Review | Saving, then removed (saved) or back to Review (failed) | type 6, then the edit: "Solve Completed!" with the buttons removed |
| Delete | Review, not daily | removed | type 7: "Solve Discarded", buttons removed |
| Cancel | Ready, Running | removed | type 7: "Timer Cancelled", buttons disabled |

Refusals, checked in this order by the store:

| Error | When | Reply |
|---|---|---|
| `ErrGone` | no timer has the ID: confirmed, deleted, cancelled, timed out, or the bot restarted | ephemeral "This timer is no longer active." |
| `ErrNotOwner` | someone else clicked | ephemeral "You cannot interact with this timer." |
| `ErrNotStarted` | Stop in Ready | ephemeral "You must start the timer first!" |
| `ErrStale` | any other click the state doesn't take: a second Confirm while saving, a double click on Start, Delete on a daily timer | bare type 6: acknowledged, nothing changes |

- **The penalty buttons toggle**, and switch freely between +2 and DNF: `/adjust_time`'s +2 guards (`WithPlus2`) don't apply to a solve not yet saved. Each toggle rebuilds the attempt with `NewAttempt(a.Raw, p)`.
- **A click while saving is refused** (`ErrStale`), so a double Confirm records one solve. The Python timer could record two.
- **A refusal never changes the timer**: not its state, not its token, not its timeout.

## The timeout

- A timer waits `IdleTimeout`, 360 s, **since the owner's last click that changed the timer**, as discord.py restarts a view's timeout on each allowed click. Each such click arms a fresh `time.AfterFunc`; a generation counter makes an older one do nothing if it fires anyway.
- **A running timer waits `RunningTimeout`, 14 minutes, instead.** Nobody clicks in the middle of a solve, so with 360 s every solve over 6 minutes was thrown away, such as a 3x3 blindfolded one or a slow 7x7. `restart` picks the wait by the timer's state, so Stop puts the timer back on 360 s. This applies to every puzzle and to `/daily`. The Python timer waited 360 s in every state.
- **The token.** A timer keeps the `AppID` and token of the latest interaction whose original response is its message: the command that showed it, then each click that changed it (type 7, or Confirm's type 6). A refusal's reply is a new message, so its token is not kept, and a refused click doesn't restart the wait either. So the token is at most 14 minutes old when the timer times out, inside its 15: 14 is close to the most possible, since the edit may take up to 30 s more (`timeoutEditLimit`). The Python timer edited with the first command's token, which dies after 15 minutes.
- **On timeout** the store removes the timer, then calls `component.TimerExpired`, which edits `@original` through that token: content "Your timer session has timed out." and the current buttons disabled; the embed is left out, so it stays. A failed edit is logged as a warning.
- A timer **still saving** when its wait ends waits again; the save decides what happens to it.

## Confirm

1. `BeginSave` (the refusals above come first, as private type-4 replies, before any deferral).
2. `endpoints.Defer`: type 6, so saving may take longer than 3 s. If the deferral fails, the timer goes back to Review and nothing is saved.
3. `RecordSolve` with the timer's owner, username, puzzle, attempt and `DailyDate`.
4. Success: `EndSave(true)` and "Solve Completed!", gold with a line per new best and one for a new 3x3 level ("🏆 **You're now sub-20!**"), green without, Current Ao5/Ao12 fields when there are enough solves (a DNF average shows `DNF`), footer "Puzzle: 3x3".
   For a 3x3, the level role check runs after this edit (`level-roles.md`). Its failures only reach the log.
5. `challenge.ErrAlreadyEntered` (a second daily timer for a day already entered): `EndSave(true)`, "Solve Not Saved" / "You already did today's daily.", buttons removed. Nothing was written.
6. Any other error: `EndSave(false)`, and the review comes back with "Couldn't save your time. Press Confirm to try again." under it, returned **with** the error (the router's error-with-reply rule), so the log has the cause.

**The timer always leaves Saving.** `EndSave(id, done)` runs in a `defer` set right after `BeginSave`, so a failed deferral or a panic (which the router turns into "Something went wrong…" on the message) puts the timer back in Review, where Confirm works again. Left in Saving, it would acknowledge and ignore every click, and `expire` would wait again every 6 minutes (`IdleTimeout`), forever. Found in the 2026-12-13 review (finding #1, a behaviour change); `TestTimerConfirmPanics` failed before the fix. `done` is set as soon as the attempt is saved, before the reply is built, so a panic after that can't offer the attempt for a second save.

Cost: one more round trip per Confirm (the deferral), 0.25–0.7 s as measured on 2026-12-07.

## `RecordSolve`

One transaction: `EnsureUser` → `InsertSolveTime` → `GetUserStat` (the bests before) → `recomputeBests` (`AllSolveTimes` → `BestsFrom` → `UpsertUserStat`, returning the history) → for a daily, `InsertDailySolve(in.DailyDate)`. `ErrAlreadyEntered` rolls everything back, the solve included.

- **New-best flags** (Python's rule): the solve's effective time beats the stored single, or there was none; the current Ao5/Ao12 beats the stored one, or there was none. A DNF sets no single and a DNF average no average best. Equal is not new. The flags only choose the lines shown: the bests written always come from the full history.
- **`NewLevel`** is the level the solve's new best Ao12 reached (`domain.md`, `level`), for a 3x3 only. It is set only together with `New.Ao12`, and only when the level differs from the one of the stored best Ao12, so the line always comes with "New Personal Best Ao12!". A user's first Ao12 counts as a new level. It needs no query of its own.
- **Current Ao5/Ao12** are `AverageOf` over the history `recomputeBests` read, newest first, so the solve just saved is in them.
- **The daily date comes from the timer** (`Timer.DailyDate`, set by `/daily` to the date of the challenge it showed; see `router.md`, "The daily challenge"), not from the clock at Confirm: a daily started at 23:58 UTC and confirmed at 00:02 counts for the scramble it solved.

## Commands

- `/stopwatch [arg]`: the option keeps Python's name, `arg` (all 14 puzzles, 3x3 when left out). Answers at once with type 4, public: "Click **Start** to begin timing. Click **Stop** when finished." and the buttons. Python deferred first; nothing here is slow.
- `/scramble`: after the picture is ready, a timer is created and its buttons ride on the deferred edit. Start replaces the scramble embed with "Timer Started!", as in Python; the picture stays as an attachment, since no edit sends `attachments`.

## Testing

| File | What it checks |
|---|---|
| `session/session_test.go` | New (IDs, state), the whole path with fake time (`testing/synctest`: 12.345678 s stops as 12.34 s), every refused click leaves the timer as it was, another user, Delete and Cancel, a failed save, the 360 s timeout and its restart on each click, the 14 minutes of a running timer (still there at 13:59, gone at 14:00, back to 6 minutes after Stop), a refused click keeping the wait and the token, no timeout while saving. |
| `component/timer_test.go` | Through a real router (`newHarness`): the buttons per state and their custom IDs and colors; the whole path with each message; new bests and a new level in gold; refusals (another user, Stop before Start, a stale click, an unknown timer); a second Confirm and a +2 during a save (re-entering the router from `RecordSolve`); a failed save and a retry; the level role check after a saved 3x3 only; a daily timer (no Delete, its date, already entered); Delete and Cancel; the timeout edit with the latest click's token; a panic while saving (back to Review, then a save; failed before the fix); a deferral Discord refuses (nothing saved, back to Review); the timeout edit's log lines (Info when it goes through, a Warn naming the timer when Discord refuses it, never the token). |
| `command/stopwatch_test.go`, `scramble_test.go` | The option, the prompt and a new Ready timer with the command's token; `/scramble`'s buttons, and none when the Scrambler fails. |
| `usecase/record_solve_test.go` | New-best flags in 11 cases (first solve, equal, +2, DNF, DNF average, first Ao5 and Ao12), the new level in 8 (first Ao12, on a barrier, over a minute, the next level, the same level, no new Ao12, a puzzle without levels), current averages, the stored bests recomputed, a new user, the daily entry, a duplicate daily rolling back. No new database test: every method `RecordSolve` calls is already tested against PostgreSQL. |

## Known trade-offs

- **Timers die on restart**, as in Python. A click afterwards gets "This timer is no longer active."
- **Two quick clicks can reach Discord out of order**: their type-7 callbacks race. Unlikely at human speed.
- **A solve longer than 14 minutes is lost**: its timer times out before Stop.
- **The measured time includes Discord's delivery of each click**, as Python's did: `StartedAt` and the stop are taken when the click reaches the handler.
- **A double Confirm, live, never reaches the bot twice**: on 2026-12-13 Discord's client sent only one of two fast clicks. The Saving state still guards against a second one (another client, or a slow first answer).

## Live check

Run on the test bot on 2026-12-13, all as expected (the steps and numbers are in `router.md`, "Live check", item 6): the full path, new bests, Delete, Cancel, Stop before Start, a second account refused, two timeouts at exactly 6:00 through the right token, a double Confirm writing one row, a click after a restart, and `/scramble`'s buttons. It also confirmed the two edit rules Discord's docs don't state, which the timer relies on: an edit leaving out `embeds` keeps them (the timeout edit), and `"components": []` removes the buttons (Confirm, Delete). A daily timer was run on 2026-12-17 with `/daily` (`router.md`, "Live check", item 8): private, no Delete, its entry written for the challenge's date, and a second daily timer's Confirm writing nothing ("Solve Not Saved"). Its Confirms edited the private message through `@original`, the request the timeout sends.
