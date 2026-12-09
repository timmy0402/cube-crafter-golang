# Domain rules (`app/domain`)

`app/domain` holds the bot's rules as plain Go types and functions, with no database, Discord or network behind them. The use cases (phase 2) and the adapters convert to and from these types. Built so far: `puzzle` and `solve`. Planned: `challenge`, `reminder` and `user` (Build Plan section 3).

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
| `app/domain/puzzle/puzzle.go` | `Puzzle`, its 11 constants, the `infos` table, `All`, `Parse`, `ErrUnknown`. Package doc. |
| `app/domain/solve/attempt.go` | `Centisecond`, `Attempt`, `NewAttempt`, `Effective`, `WithPlus2`, `WithDNF`, the errors. Package doc. |
| `app/domain/solve/penalty.go` | `Penalty`, its three constants, `String`, `ParsePenalty`, `ErrUnknownPenalty`. |
| `app/domain/solve/average.go` | `Mean`, `AverageOf`, `roundedMean`. |
| `app/domain/solve/bests.go` | `PersonalBests`, `BestsFrom`, `bestAverage`. |

## The import rule

`TestImportsOnlyStdlib` parses every non-test `.go` file under `app/domain` (`parser.ImportsOnly`), skipping `testdata`. It fails on any import that `allowedImport` refuses.

- **Allowed:** `cubecrafter/app/domain` and everything under it, and stdlib paths, meaning paths with no dot in their first element.
- **Refused:** anything else under the module, the bare module path, every third-party path, and `"C"` (cgo).
- **Checked first:** the module path `cubecrafter`. It has no dot, so the stdlib rule alone would let `cubecrafter/app/adapter/postgres` through.
- **No vacuous pass:** the test also fails if it checked no files in `puzzle` or `solve`.

A new domain package needs no change: the walk finds it. Test files aren't checked, but they are expected to stay stdlib-only too.

The other half of the Build Plan's guard, "`app/usecase` never imports an adapter", comes with `app/usecase`.

## `puzzle`

`Puzzle` is a `uint8`. The zero value is not a puzzle: its `Key`, `Name` and `ScrambleCode` are empty and its `SessionsCap` is 0. The constants are in the order the commands offer them. One table, `infos`, indexed by `Puzzle`, holds everything, so there are no parallel maps to keep in step.

| Constant | `Key()` | `Name()` | `ScrambleCode()` | `SessionsCap()` | `IsNxN()` |
|---|---|---|---|---|---|
| `Cube2` … `Cube7` | `2x2` … `7x7` | `2x2` … `7x7` | `TWO` … `SEVEN` | 10, 10, 10, 7, 6, 5 | true |
| `Pyraminx` | `PYRA` | `pyraminx` | `PYRA` | 0 | false |
| `Square1` | `SQ1` | `square1` | `SQ1` | 0 | false |
| `Megaminx` | `MEGA` | `megaminx` | `MEGA` | 0 | false |
| `Skewb` | `SKEWB` | `skewb` | `SKEWB` | 0 | false |
| `Clock` | `CLOCK` | `clock` | `CLOCK` | 0 | false |

- **`Key`** is what `puzzle_type` stores and what a command option sends. `Parse(key)` reverses it, matching exactly (`"3X3"`, `"THREE"` and `"pyraminx"` are all `ErrUnknown`). `String()` returns the key, or `Puzzle(n)` for an invalid value.
- **`Name`** is the label shown in command choices. The Python bot's embeds show the key (`PYRA`), not the label.
- **`SessionsCap`** is the most scrambles one `/sessions` gives. Bigger cubes have longer scrambles, so fewer fit in Discord's 2,000-character message. 0 means `/sessions` doesn't offer the puzzle.
- **`/sessions` option values:** Python used the Scrambler codes (`TWO`) as its option values. When `/sessions` is built, the Go bot can use keys and call `ScrambleCode()`.
- **`All()`** returns the 11 in order, for building command choices.

## `solve`

### Times

Every time is a `time.Duration` holding a whole number of centiseconds.

- **Storing:** the columns hold `int(d / solve.Centisecond)`.
- **Reading:** `time.Duration(cs) * solve.Centisecond`.
- **`NewAttempt(raw, penalty)`** truncates `raw` to the centisecond, as WCA regulation 9f1 truncates a single under 10 minutes. Longer times keep their centiseconds too. Regulation 9f2 truncates them to whole seconds, but the Python bot never applied that rule, so the Go bot doesn't either. It returns `ErrNegativeTime` for a negative time (the column has `CHECK raw_cs >= 0`) and `ErrUnknownPenalty` for an invalid penalty.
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

- **The guards apply to `/adjust_time` only.** The timer's review buttons (phase 5) toggle `Penalty` directly, as Python's do: `+2` pressed on a DNF switches it to +2.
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
- Ao12 whose middle ten sum to 100.05: 10.005, giving **10.01**. Python's float could have landed on either side of the half, so the phase 2 parity check may see 0.01 s differences here.

### `BestsFrom(history)`

`history` is the user's complete history for one puzzle, **newest first**, like every list of attempts in the package. The result doesn't depend on the order, since the windows are the same runs read backwards. The newest-first rule exists for `AverageOf`: one list then serves both. `RecordSolve` can recompute the bests and take the current Ao5 and Ao12 from the history it already holds. Before this rule (fixed on 2026-12-08), `BestsFrom` was documented oldest first. Passing that list to `AverageOf` would have averaged the user's *first* five solves, with no error.

- **`Single`:** the smallest `Effective` time among attempts that aren't DNFs.
- **`Ao5`, `Ao12`:** the smallest `AverageOf` over every window of 5 or 12 consecutive attempts. A DNF average is skipped.
- **Unset:** a best with no qualifying solve or window is `nil`.

Example: history 10, 9, 11, 12, 13 (in either order). The single is 9. The only Ao5 window drops 9 and 13, giving 11. There are fewer than 12 solves, so Ao12 is nil.

## Using it from the adapters (phase 2)

- **Penalty column:** `a.Penalty.String()` to write, `solve.ParsePenalty` to read.
- **`puzzle_type`:** `p.Key()` to write, `puzzle.Parse` to read.
- **History queries:** both `RecentSolveTimes` and `AllSolveTimes` return newest first (`solve_at DESC, time_id DESC`), the order every `solve` function expects.
- **Time columns:** `int(a.Raw / solve.Centisecond)` to write. To read, build the attempt from the row's `time.Duration(cs) * solve.Centisecond` and its penalty, then set `ID` and `At`.
- **Duplicates:** `postgres/model.go` still has its own `PenaltyCompleted`/`PenaltyPlus2`/`PenaltyDNF` strings. Remove them when the rows convert to domain types.

## Tests

```sh
go test ./app/domain/...
```

No database, no network, no `TEST_DATABASE_URL`.

| File | Covers |
|---|---|
| `domain_test.go` | The guard's rule on stdlib, domain (including the root `app/domain`, but not `app/domainx`), adapter, use-case, third-party and `C` paths; the walk over the real files. |
| `puzzle/puzzle_test.go` | `All` order; every puzzle's key, name, Scrambler code, cap and `IsNxN` against `_constants.py`; `Parse` round trip and exact matching; invalid values. |
| `solve/penalty_test.go` | The stored strings; `ParsePenalty` round trip; strict rejection (`""`, `completed`, `dnf`, `"+2 "`). |
| `solve/attempt_test.go` | `NewAttempt` truncation and both errors; `Effective` for each penalty; every `WithPlus2`/`WithDNF` transition, with `errors.Is` on each guard. |
| `solve/average_test.go` | Every `test_wca_avg.py` case; `n < 3`; a +2 counting as `Raw + 2`; rounding at a third, two thirds and exactly half a centisecond; input never modified. |
| `solve/bests_test.go` | The three `recalculate_user_pbs` cases; empty history; under 5 solves; +2 singles; a DNF window skipped; the best window not the latest; 12 solves; a DNF Ao12. Every case also runs on the reversed history, which pins down that the order doesn't matter. |
| `solve/mock_test.go` | Helpers only: `secs` (seconds to whole centiseconds without float error), `done`, `plus2At`, `dnf`, `times`, `show`. |

## Adding a domain package

1. Create `app/domain/<name>/` that imports only the stdlib and other domain packages. Put the package doc in its main file.
2. Write table-driven tests in `<file>_test.go`, with shared helpers in `mock_test.go`. No fakes should be needed.
3. Nothing to register: the import guard finds the new package itself.

## Not built yet

- `challenge` (`DateFor`, one entry per UTC day), `reminder` (`Schedule`, `IsDue`, with a DST test), `user`.
- New-PB flags for the solve embed: compare `PersonalBests` before and after a write. This comes with `RecordSolve`.
- Formatting a time for display (`12.34s`, `DNF`). It belongs with the embeds when the solve commands are built.
