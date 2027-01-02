# Domain rules (`app/domain`)

`app/domain` holds the bot's rules as plain Go types and functions, with no database, Discord or network behind them. The adapters convert to and from these types, and the use cases work in them. All five packages from Build Plan section 3 are built: `puzzle`, `solve`, `challenge`, `reminder` and `user`. There are also `civil`, for calendar dates, and `level`, for the 3x3 levels (sub-20), added after the port.

Fixed choices:
- Domain code imports only the stdlib and other domain packages. A test enforces this.
- Every time is a whole number of centiseconds.
- A `+2` is never folded into the stopped time.
- Personal bests are only ever computed from the whole history.

Reference behaviour, in the Python bot at `..\cube-crafter`:

| Python | Ported to |
|---|---|
| `src/stats/personal_best.py`: `calculate_wca_avg` | `solve.AverageOf` |
| `src/stats/personal_best.py`: `recalculate_user_pbs` | `solve.BestsFrom` |
| `src/cogs/solve_commands.py:271-285`: the `/adjust_time` guards | `Attempt.WithPlus2`, `Attempt.WithDNF` |
| `src/cogs/_constants.py`: `PUZZLE_CHOICES`, `SCRAMBLE_API_MAP`, `SESSIONS_MAX_COUNT` | `puzzle` |
| `test/test_wca_avg.py`, and the `recalculate_user_pbs` tests in `test/test_personal_best.py` | `average_test.go`, `bests_test.go` |

`update_user_pbs` and `update_user_average_best`, the incremental updates, are deliberately not ported (Build Plan 12.3). Their tests aren't either.

## Files

| File | Contents |
|---|---|
| `app/domain/domain.go` | Package doc only: states the import rule. |
| `app/domain/domain_test.go` | The import guard: `allowedImport`, `TestAllowedImport`, `TestImportsOnlyStdlib`. |
| `app/domain/puzzle/puzzle.go` | `Puzzle`, its 14 constants, `last`, the `infos` table, `All`, `Parse`, `ErrUnknown`. Package doc. |
| `app/domain/puzzle/moves.go` | `CleanMoves`: turns the curly apostrophes and prime sign (`’ ‘ ′`) that phones type into `'`. It doesn't check the moves; the Scrambler does. |
| `app/domain/solve/attempt.go` | `Centisecond`, `Attempt`, `NewAttempt`, `Effective`, `WithPlus2`, `WithDNF`, the errors. Package doc. |
| `app/domain/solve/penalty.go` | `Penalty`, its three constants, `String`, `ParsePenalty`, `ErrUnknownPenalty`. |
| `app/domain/solve/average.go` | `Mean`, `AverageOf`, `roundedMean`. |
| `app/domain/solve/bests.go` | `PersonalBests`, `BestsFrom`, `bestAverage`. |
| `app/domain/civil/civil.go` | `Date`, `DateOf`, `String`, `IsZero`, `Compare`, `Before`. Package doc. |
| `app/domain/challenge/challenge.go` | `Puzzle` (3x3), `DateFor`, `Daily`, `Entry`, `Standing`, `Rank`, `ErrAlreadyEntered`. Package doc. |
| `app/domain/level/level.go` | `Puzzle` (3x3), `Level`, the `barriers`, `All`, `Of`, `Next`, `BestOf`, `Gap`. Package doc. |
| `app/domain/reminder/reminder.go` | `Schedule`, `ParseSchedule`, `Time`, `Timezone`, `Equal`, `LocalDate`, `IsDue`, `Reminder`, `Active`, `ErrInvalidTime`, `ErrInvalidTimezone`. Package doc. |
| `app/domain/user/user.go` | `User`. Package doc. No logic, so no test file. |

## The import rule

`TestImportsOnlyStdlib` parses every non-test `.go` file under `app/domain` (`parser.ImportsOnly`), skipping `testdata`. It fails on any import that `allowedImport` refuses.

- **Allowed:** `cubecrafter/app/domain` and everything under it, and stdlib paths, meaning paths with no dot in their first element.
- **Refused:** anything else under the module, the bare module path, every third-party path, and `"C"` (cgo).
- **Checked first:** the module path `cubecrafter`. It has no dot, so the stdlib rule alone would let `cubecrafter/app/adapter/postgres` through.
- **No vacuous pass:** the test also fails if it checked no files in one of `challenge`, `civil`, `level`, `puzzle`, `reminder`, `solve` or `user`.

A new domain package needs no change: the walk finds it. Test files aren't checked, but they are expected to stay stdlib-only too.

The other half of the Build Plan's guard, "`app/usecase` never imports an adapter", comes with `app/usecase`.

## `puzzle`

`Puzzle` is a `uint8`. The zero value is not a puzzle: its `Key`, `Name` and `EventID` are empty and its `SessionsCap` is 0. The constants are in the order the commands offer them. One table, `infos`, indexed by `Puzzle`, holds everything, so there are no parallel maps to keep in step.

| Constant | `Key()` | `Name()` | `EventID()` | `SessionsCap()` | `IsNxN()` |
|---|---|---|---|---|---|
| `Cube2` … `Cube7` | `2x2` … `7x7` | `2x2` … `7x7` | `222` … `777` | 10, 10, 10, 7, 6, 5 | true |
| `Pyraminx` | `PYRA` | `pyraminx` | `pyram` | 0 | false |
| `Square1` | `SQ1` | `square1` | `sq1` | 0 | false |
| `Megaminx` | `MEGA` | `megaminx` | `minx` | 0 | false |
| `Skewb` | `SKEWB` | `skewb` | `skewb` | 0 | false |
| `Clock` | `CLOCK` | `clock` | `clock` | 0 | false |
| `FTO` | `FTO` | `FTO` | `fto` | 0 | false |
| `Cube3OH` | `3x3OH` | `3x3 one-handed` | `333oh` | 0 | false |
| `Cube3BLD` | `3x3BLD` | `3x3 blindfolded` | `333bf` | 0 | false |

The last three were added on 2026-12-26, when the API began to offer them; the Python bot never had them. One-handed and blindfolded are WCA events on a 3x3, kept as puzzles of their own so that their times and bests stay apart from normal 3x3 solves. They are the new events whose solves are timed and usually fit in the 14 minutes a running timer waits for Stop (`timer.md`), which 4x4 and 5x5 blindfolded often don't. A blindfolded solve is timed from Start, memorising included, and gets an Ao5 and Ao12 like every puzzle.

- **`Key`** is what `puzzle_type` stores and what a command option sends. `Parse(key)` reverses it, matching exactly (`"3X3"`, `"333"` and `"pyraminx"` are all `ErrUnknown`). `String()` returns the key, or `Puzzle(n)` for an invalid value.
- **`Name`** is the label shown in command choices. The Python bot's embeds show the key (`PYRA`), not the label.
- **`EventID`** is the WCA's own ID for the event, which the Scrambler API uses in its addresses (scrambler.md). It is never stored.
- **`SessionsCap`** is the most scrambles one `/sessions` gives. Bigger cubes have longer scrambles, so fewer fit in Discord's 2,000-character message. 0 means `/sessions` doesn't offer the puzzle.
- **`HasSolver`** says whether the Scrambler can solve the puzzle's scrambles: 2x2, 3x3, pyraminx and skewb. `/solve` offers only those.
- **`/sessions` option values:** Python used the old Scrambler's codes (`TWO`) as its option values. The Go bot sends the keys (`2x2`), and the client converts with `EventID()` when it calls the Scrambler.
- **`CheckSessions(n)`** holds the `/sessions` rule: `ErrNoSessions` for a puzzle it doesn't offer, `ErrTooFewScrambles` below 1, `ErrTooManyScrambles` above `SessionsCap`. **`MaxSessionsCap()`** (10) is the `count` option's maximum (scrambler.md).
- **`All()`** returns the 14 in order, for building command choices. `All`, `Parse` and the table lookup all stop at the constant `last`, which is the end of `infos`, so a new puzzle needs only its constant, at the end, and its row in `infos`. `puzzle_type` is plain text with no list of values in the database, so it needs no migration.

## `solve`

### Times

Every time is a `time.Duration` holding a whole number of centiseconds.

- **Storing:** the columns hold `int(d / solve.Centisecond)`.
- **Reading:** `time.Duration(cs) * solve.Centisecond`.
- **`NewAttempt(raw, penalty)`** truncates `raw` to the centisecond, as WCA regulation 9f1 truncates a single under 10 minutes. Longer times keep their centiseconds too. Regulation 9f2 truncates them to whole seconds, but the Python bot never applied that rule, so the Go bot doesn't either. It returns `ErrNegativeTime` for a negative time (the column has `CHECK raw_cs >= 0`) and `ErrUnknownPenalty` for an invalid penalty.
- **Always build an `Attempt` with `NewAttempt`**, the timer's Stop included. `Raw` is an exported field, so a struct literal such as `Attempt{Raw: time.Since(start)}` compiles but skips the truncation. The extra precision then flows through `Effective`, `AverageOf` and `BestsFrom`. The user would see 12.35 on the timer (`%.2f` rounds), while the database stores 1234 (integer division truncates) and `/time` later shows 12.34. Struct literals are fine in tests and for values already in whole centiseconds. Decided on 2026-12-08: keep the field exported and rely on this rule, rather than unexporting `Raw` and adding a `Raw()` method.
- **Rounding vs truncation:** the Python timer *rounded* (`round(end - start, 2)`), so a new Go time can be 0.01 s below what Python would have stored. Copied data is read as stored, so it isn't affected.

### Penalty and Attempt

| Penalty | Stored as | `Effective()` |
|---|---|---|
| `PenaltyNone` | `Completed` | `Raw, true` |
| `PenaltyPlus2` | `+2` | `Raw + 2s, true` |
| `PenaltyDNF` | `DNF` | `0, false` |

`ParsePenalty` is strict. The column is `NOT NULL` and holds exactly these three strings; the data copy turns Python's NULL into `Completed`.

`Attempt{ID, Raw, Penalty, At}`. `ID` and `At` are zero until the attempt is stored.

| From | `WithPlus2()` | `WithDNF()` |
|---|---|---|
| None | +2 | DNF |
| +2 | `ErrAlreadyPlus2`, unchanged | DNF, `Raw` kept |
| DNF | `ErrPlus2OnDNF`, unchanged | DNF (idempotent) |

- **The guards apply to `/adjust_time` only.** The timer's review buttons (built in phase 5, `session.Store.TogglePlus2` / `ToggleDNF`) toggle the penalty, as Python's do, rebuilding the attempt with `NewAttempt(a.Raw, p)`: `+2` pressed on a DNF switches it to +2 (timer.md).
- **`WithDNF` returns no error**, because it can't fail. The Build Plan sketched `(Attempt, error)`.

### `AverageOf(attempts, n)`

`attempts` are most recent first, and only the first `n` count.

| Case | Result |
|---|---|
| `n < 3`, or fewer than `n` attempts | `ok == false`: no average at all |
| 0 DNFs | drop the best and the worst, average the rest |
| 1 DNF | the DNF is the worst: drop it and the best, average the rest |
| 2 or more DNFs | `Mean{DNF: true}` |

`Mean.Duration` is rounded **half up** to the centisecond, in integer arithmetic (`roundedMean`). There are three reasons:
- the columns hold whole centiseconds
- WCA regulation 9f1 rounds averages under 10 minutes this way. Regulation 9f2 rounds longer ones to whole seconds; that isn't applied, as in the Python bot.
- SQL Server rounded Python's float when it stored it in `DECIMAL(10,2)`

Examples:
- Ao5 of 9.00, 10.00, 10.00, 10.01, 11.00: 30.01 / 3 = 10.0033, giving **10.00**.
- Ao5 of 9.00, 10.00, 10.01, 10.01, 11.00: 30.02 / 3 = 10.0067, giving **10.01**.
- Ao12 whose middle ten sum to 100.05: 10.005, giving **10.01**. Python's float could have landed on either side of the half, so `go run ./cmd/migratedata parity` may see 0.01 s differences here, and marks them as the rounding edge.

### `BestsFrom(history)`

`history` is the user's complete history for one puzzle, **newest first**, like every list of attempts in the package. The result doesn't depend on the order, since the windows are the same runs read backwards. The newest-first rule exists for `AverageOf`: one list then serves both. `RecordSolve` can recompute the bests and take the current Ao5 and Ao12 from the history it already holds. Before this rule (fixed on 2026-12-08), `BestsFrom` was documented oldest first. Passing that list to `AverageOf` would have averaged the user's *first* five solves, with no error.

- **`Single`:** the smallest `Effective` time among attempts that aren't DNFs.
- **`Ao5`, `Ao12`:** the smallest `AverageOf` over every window of 5 or 12 consecutive attempts. A DNF average is skipped.
- **Unset:** a best with no qualifying solve or window is `nil`.

Example: history 10, 9, 11, 12, 13 (in either order). The single is 9. The only Ao5 window drops 9 and 13, giving 11. There are fewer than 12 solves, so Ao12 is nil.

## `civil`

`Date{Year, Month, Day}` is a calendar date with no time of day and no zone: what a PostgreSQL `date` column holds. The stdlib has no such type. The Build Plan's signatures used Google's `cloud.google.com/go/civil`, which the import rule forbids, so this package provides the same name.

- **`DateOf(t)`** takes the date in `t`'s own location. Use `DateOf(t.UTC())` for the UTC date and `DateOf(t.In(loc))` for a local date.
- **The zero `Date`** comes before every real date, so it can mean "never", as in a reminder's `LastSent` before its first send.
- **Comparing:** `Compare` and `Before`. `==` works, because the fields are comparable.
- **Why not a `time.Time` at midnight?** Two midnights in different zones are different instants, and `==` on `time.Time` also compares the location. A date has neither problem.

## `challenge`

- **`Puzzle`** is `puzzle.Cube3`: every daily is a 3x3. The generator always asks the Scrambler for a `333`.
- **`DateFor(t)`** is the UTC date at `t`, the only definition of "today" for the daily challenge. 23:30 on Dec 8 in New York is already the Dec 9 challenge, and 08:00 on Dec 9 in Tokyo is still Dec 8's.
- **`Daily{Date, Puzzle, Scramble, Image}`** is one day's challenge. The Build Plan called it `DailyChallenge`; that would read `challenge.DailyChallenge`.
- **`Entry{UserID, Date, Attempt}`**: one per user per UTC day. The unique key `daily_solves (user_id, solve_date)` enforces it. `ErrAlreadyEntered` is what the use case returns, and what the adapter maps a unique violation to. **`Entry.Attempt.ID` stays 0.** `daily_solves` has no `time_id`, and its `solve_id` is another table's id. Put there, it would let `/adjust_time` or `/delete_time` act on an unrelated solve. **An entry never changes after it's recorded.** `/adjust_time` and `/delete_time` edit only `solve_times`, so the leaderboard shows the daily attempt as it was confirmed. Build Plan 14.12, decided 2026-12-08: keep it.
- **`Rank(standings)`** sorts a leaderboard. Finished attempts come first, by `Effective` time, so a +2 counts. DNFs follow, by their stopped time. Equal results are listed by username, so two calls never show them in a different order. Apart from that tie-break, this is the order of the old `ORDER BY` (status class, then `SolveTime`), whose `SolveTime` already included the +2. The ranking lives here rather than in SQL, so it is tested, and the `Leaderboard` query can return rows in any order.
- **`Places(ranked)`** gives each standing of a ranked list its place. Equal results share one, and the next place counts everyone ahead: 1, 1, 3. "Equal" is the comparison `Rank` sorts by, without the username: a 9.00 with a +2 ties a clean 11.00, and two DNFs tie by their stopped time, but a DNF never ties a finished time.
- **`Standing.Level`** is the user's 3x3 level now, not on the day of the entry. `Rank` ignores it.

## `level`

What cubers call "being sub-20": averaging under 20 seconds. Added on 2026-12-28; the Python bot never had it.

- **The best Ao12 decides** (the owner's choice), the one stored in `user_stats`. One lucky single can't earn a level, and 12 solves are enough to get one. Nothing new is stored: a level is always worked out from that best, so it can't drift from it, and it only drops when a deleted or adjusted solve takes the best away.
- **`Puzzle`** is `puzzle.Cube3`, the only puzzle with levels. `3x3OH` and `3x3BLD` are puzzles of their own and have none.
- **`Level`** is the barrier in whole seconds; the zero `Level` is no level yet. It is a plain `int`, so a `challenge.Standing` stays comparable with `==`.
- **The barriers:** 60, 45, 30, 25, 20, 15, 12, 10, 9, 8, 7, 6, 5. To change them, edit the `barriers` array, slowest first; nothing else lists them.
- **`Of(ao12)`** is the fastest barrier `ao12` is **under**: exactly 20.00 is sub-25, 19.99 is sub-20. Nil, or 60 seconds and over, is no level.
- **`Next()`** is the level to aim for: 60 from no level, and `ok == false` from 5.
- **`All()`** is every level, slowest first: the roles `/level_roles on` creates.
- **`BestOf(levels)`** is the fastest of some levels that someone has reached: their own if it is there, otherwise the closest slower one. It chooses the role in a server where an admin deleted some (`level-roles.md`).
- **`Gap(ao12)`** is how much faster the Ao12 has to be to reach a level, counted to the last centisecond under the barrier. From 21.32 to sub-20 it is 1.33, not 1.32, so on the barrier itself it is 0.01 and never 0.

## `reminder`

**`ParseSchedule(hhmm, tz)`** is the one validator for both reminder modals, and for rows read back from the database.

| Step | Rule |
|---|---|
| Spaces | Trimmed from both inputs. |
| Time | Must match `^([01][0-9]|2[0-3]):[0-5][0-9]$`, the same pattern as the `reminder_time` CHECK. So `09:00` passes, and `9:00`, `24:00` and `0900` fail. Checked first. Failure: `ErrInvalidTime`. |
| Zone | Loaded with `time.LoadLocation`. `""` and `"Local"` are rejected first, because `LoadLocation` would take them as UTC and as the server's own zone. Failure: `ErrInvalidTimezone`. |

`Schedule`'s fields are unexported, unlike `Attempt.Raw`. Its validity is the whole point, and callers only need the stored strings, from `Time()` (`"09:00"`) and `Timezone()` (`"America/New_York"`).

The zero `Schedule` is never due. Its `Time()` and `Timezone()` are both empty, so saving one by mistake fails the `reminder_time` CHECK rather than storing midnight in no zone.

**Compare schedules with `Equal`, never `==`.** `time.LoadLocation` returns a new `*time.Location` on every call (only `UTC` is shared), so `==` is false for two identical New York schedules. `reflect.DeepEqual` is no safer, because it compares the location's internal cache too. In repository tests, compare a `Reminder` field by field, using `Schedule.Equal`.

**`IsDue(now, lastSent)`** is the whole per-minute decision. `lastSent` is the user's local date the reminder last fired, or the zero `Date` if never.

| Situation | Due? |
|---|---|
| Before the time, in the user's zone | no |
| At or after the time, not sent today | yes. A late check after a restart still fires that day. |
| `lastSent` is the local today | no |
| `lastSent` is after the local today | no. The old code only checked equality; the two agree unless the data is odd. |
| A DST jump skips the time (02:30 on a spring-forward night) | fires at the first check after the jump (03:00) |
| A DST fall-back repeats the time | the first one fires; the repeat finds `lastSent` already set to today |
| Zero `Schedule` | no |

**`LocalDate(now)`** is what to store in `last_sent_date` after a reminder fires: the user's local date, not the UTC date.

Worked example: a reminder at 23:59 in `America/Los_Angeles`, checked at 07:59 UTC on Dec 9.
1. It's 23:59 on Dec 8 in Los Angeles.
2. If `lastSent` is Dec 7 or earlier, it's due.
3. `LocalDate` returns Dec 8, although the UTC date is already Dec 9.

**`Reminder{ID, UserID, Schedule, Active, LastSent}`** is one user's reminder. **`Active`** embeds a `Reminder` and adds the `DiscordID` to send it to: what `ActiveDailyReminders` returns to the dispatcher.

- **Zone database:** the tests import `time/tzdata`, so DST rules don't depend on the machine. `cmd/main.go` imports it too, as a fallback. The image (distroless `static`) already ships zone files in `/usr/share/zoneinfo`, and Go reads those first, so the embedded copy is only used on a base image without them (such as `scratch`). An earlier note here said distroless has no zoneinfo; that was wrong.
- **Bad stored zone:** a stored zone that no longer loads fails `ParseSchedule`. The dispatcher should skip that row and log it.
- **`last_sent_date` is a local date**, the one exception to "dates are UTC" in `CLAUDE.md`. Store `Schedule.LocalDate(now)` after sending. Storing the UTC date breaks the once-a-day rule: a reminder at 17:00 in Los Angeles fires at 01:00 UTC the next day, so the UTC date would mark *tomorrow* as sent, and the reminder would fire only every other day.
- **Changing a reminder clears `last_sent_date`.** `UpsertDailyReminder` sets it to NULL, and `is_active` to true, on every insert or update, as the old upsert did. Otherwise a reminder moved to a later time won't fire again until tomorrow. A time zone change can skip a whole day: a Tokyo user who already got the Dec 8 reminder and switches to Los Angeles would be blocked on LA's Dec 7 *and* Dec 8.

## `user`

`User{ID, DiscordID, Name}` has no logic. It's the one home for the link between a Discord account and its rows, and `EnsureUser` returns it. `join_date` isn't carried, because no feature reads it.

## Using it from the adapters

The postgres adapter's conversions (times, penalties, puzzles, dates, the nullable `last_sent_date`, reminder columns, the daily entry conflict) are in `.claude/docs/postgres.md`, under Conversions.

## Tests

```sh
go test ./app/domain/...
```

No database, no network, no `TEST_DATABASE_URL`.

| File | Covers |
|---|---|
| `domain_test.go` | The guard's rule on stdlib, domain (including the root `app/domain`, but not `app/domainx`), adapter, use-case, third-party and `C` paths; the walk over the real files. |
| `puzzle/puzzle_test.go` | `All` order; every puzzle's key, name, cap and `IsNxN` (the first 11 against `_constants.py`), and its WCA event ID; `Parse` round trip and exact matching; which have a solver; invalid values. |
| `puzzle/moves_test.go` | `CleanMoves`: each of the three characters, moves already plain, line breaks kept. |
| `solve/penalty_test.go` | The stored strings; `ParsePenalty` round trip; strict rejection (`""`, `completed`, `dnf`, `"+2 "`). |
| `solve/attempt_test.go` | `NewAttempt` truncation and both errors; `Effective` for each penalty; every `WithPlus2`/`WithDNF` transition, with `errors.Is` on each guard. |
| `solve/average_test.go` | Every `test_wca_avg.py` case; `n < 3`; a +2 counting as `Raw + 2`; rounding at a third, two thirds and exactly half a centisecond; input never modified. |
| `solve/bests_test.go` | The three `recalculate_user_pbs` cases; empty history; under 5 solves; +2 singles; a DNF window skipped; the best window not the latest; 12 solves; a DNF Ao12. Every case also runs on the reversed history, which pins down that the order doesn't matter. |
| `solve/mock_test.go` | Helpers only: `secs` (seconds to whole centiseconds without float error), `done`, `plus2At`, `dnf`, `times`, `show`. |
| `civil/civil_test.go` | `DateOf` in UTC and in New York; `String` padding; `Compare`/`Before` by year, then month, then day; zero before every date; `IsZero`. |
| `challenge/challenge_test.go` | `DateFor` on both sides of UTC midnight, west and east of UTC; `Puzzle` is 3x3; `Rank`: effective time with a +2, DNFs last by stopped time, ties by username, a nil slice; `Places`: ties at the top and in the middle, a +2, DNFs, nobody. |
| `level/level_test.go` | `Of` on both sides of a barrier, over a minute, faster than every barrier, no Ao12; `Next` from no level and from the last; `All`, a copy; `BestOf` with levels missing, only faster ones, none, and no level yet; `Gap`, checked by taking it off the Ao12: that reaches the level, a centisecond less doesn't. |
| `reminder/reminder_test.go` | `ParseSchedule`: boundaries, spaces, every bad time shape, unknown, empty, `Local` and path-like zones, the time checked first. `IsDue`: before, at and after the time; a late check; sent today; sent after today; 23:59 west of UTC; a new local day east of UTC; a DST skip; the zero schedule. `TestIsDueFallBack` walks through the repeated hour on 2026-11-01. `LocalDate`; the zero schedule's empty `Time`. `TestEqual`: schedules loaded twice, a different minute or zone, zero against zero, zero against midnight UTC. |

Test files that load zones import `time/tzdata`.

## Adding a domain package

1. Create `app/domain/<name>/` that imports only the stdlib and other domain packages. Put the package doc in its main file.
2. Write table-driven tests in `<file>_test.go`, with shared helpers in `mock_test.go`. No fakes should be needed.
3. The import guard finds the new package itself. Add its name to the list at the end of `TestImportsOnlyStdlib`, so the test also fails if the walk ever misses it.

## Not built yet

- The preset time zone list for the reminder select menu (24 zones plus "Other"). It's UI data, so it comes with phase 5 in `app/endpoints`.
- Which day's entry the reminder dispatcher checks before sending: the user's local date, as before, or the UTC challenge date. Build Plan 14.11.
- A cache of loaded time zones, if `LoadLocation` for every active reminder every minute ever shows up in a profile.
- New-PB flags for the solve embed: compare `PersonalBests` before and after a write. This comes with `RecordSolve`.

Formatting a time for display (`12.34s`, `DNF`) isn't domain logic: it is `embed.Seconds` and `embed.Mean` in `app/endpoints/embed/solve.go`.
