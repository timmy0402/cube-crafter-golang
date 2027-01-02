# Use cases (`app/usecase`)

`app/usecase` is the application layer: what a command or a job does, written against the ports in `ports.go` and the domain rules, never against an adapter. A use case knows nothing about Discord; the command handler turns its result into a reply. The use cases are built with their commands, so this package grows phase by phase.

Fixed choices:
- One struct per use case, built with a constructor that takes the ports it needs, and one `Execute` method that returns a plain result (Build Plan 5).
- Imports: the standard library, `app/domain` and `app/usecase` only. `usecase_test.go` enforces it.
- A write runs in one transaction, and calls `EnsureUser` first. Three exceptions: `DisableReminder`, the reminder job's `MarkReminderSent`, and the level role use cases (see Writes).
- A refusal is a sentinel error returned from inside the transaction, so nothing it wrote survives.
- Personal bests are only ever written by `recomputeBests`, from the whole history.

## Files

| File | Contents |
|---|---|
| `usecase.go` | Package doc. |
| `ports.go` | `UserRepo`, `SolveRepo`, `StatsRepo`, `ChallengeRepo`, `ReminderRepo`, `Store`, `TxManager`, `TxFunc`; `ScrambleSource` (`One`, `Many`), `Scramble{Text, Image}` and `ErrScramblerUnavailable`, which every error of a `ScrambleSource` wraps. `TrainerSource` (`Case`) and `TrainerCase{ID, Scramble}`: its errors wrap the same sentinel, and its sets and case IDs are plain strings, since this package can't import `catalog`. `SolutionSource` (`Solution`), `SolutionChecker` (`Check`: whether moves solve a scramble), and `*MovesError{Detail}`: moves a user gave that the Scrambler refuses, which doesn't match `ErrScramblerUnavailable`. `MemberSource` (`GuildMembers`) and `Guild{Name, MemberIDs}`, whose IDs may be shared and must not be changed. `Clock` (`Now`) and `ClockFunc`, a function that is a `Clock` as `TxFunc` is a `TxManager`: `cmd/main.go` wires `ClockFunc(time.Now)`. `Notifier` (`RemindDaily`, named for its intent so the message text stays in `embed`), `ErrRecipientUnreachable`, which a `Notifier`'s error wraps when the user can't be messaged, and `ErrRateLimited`, which it wraps when nothing was sent because of a rate limit. For level roles: `LevelRoleRepo` with `LevelRoleState` and `LevelRoleServer`, `GuildRoleSource` (`GuildRoles`), `LevelRoleManager`, which includes it, `MemberRoleManager` with `GuildMember{RoleIDs, Pending}`, and `ErrMissingPermission`, `ErrUnknownGuild`, `ErrUnknownMember`, `ErrUnknownRole`, `ErrTooManyRoles`. |
| `solve.go` | `ErrSolveNotFound`, `ErrNotYourSolve`; `ownedSolve` (a solve and its puzzle, if it is the user's); `recomputeBests` (`AllSolveTimes` → `solve.BestsFrom` → `UpsertUserStat`, returning the history it read). |
| `solve_history.go` | `SolveHistory` (`/time`), `SolveHistoryResult`, `historyLength` (15), `average`. |
| `personal_bests.go` | `ShowPersonalBests` (`/personal_bests`), `PersonalBestsResult`. |
| `delete_solve.go` | `DeleteSolve` (`/delete_time`), `DeleteSolveInput`. |
| `adjust_solve.go` | `AdjustSolve` (`/adjust_time`), `AdjustSolveInput`, `AdjustSolveResult`, `AdjustOp` (`AdjustPlus2`, `AdjustDNF`). |
| `scramble.go` | `GetScramble` (`/scramble`) and `GetSessions` (`/sessions`). |
| `get_trainer_case.go` | `GetTrainerCase` (`/train`). |
| `solve_scramble.go` | `SolveScramble` (`/solve`), `SolveScrambleResult`. |
| `check_solution.go` | `CheckSolution` (`/check`), `CheckSolutionInput`. |
| `leaderboard.go` | `Leaderboard` (`/leaderboard`), `LeaderboardResult`. |
| `record_solve.go` | `RecordSolve` (the timer's Confirm), `RecordSolveInput`, `RecordSolveResult`, `NewBests`, `newBests`, `newLevel`, `faster`. |
| `start_daily.go` | `StartDaily` (`/daily`), `StartDailyResult`, `ErrNoDailyScramble`. |
| `set_reminder.go` | `SetReminder` (the reminder forms), `SetReminderInput`. |
| `show_reminder.go` | `ShowReminder` (`/reminder show`). |
| `disable_reminder.go` | `DisableReminder` (`/reminder disable`). |
| `generate_daily.go` | `GenerateDailyScramble` (the daily scramble job), `GenerateDailyResult`. |
| `enable_level_roles.go`, `disable_level_roles.go` | `EnableLevelRoles` and `DisableLevelRoles` (`/level_roles on`, `off`), with their results. |
| `sync_level_roles.go` | `SyncLevelRoles` (the level role check), `SyncLevelRolesInput`, `SyncLevelRolesResult`, `ErrLevelRolesStopped`, its limits. |
| `dispatch_reminders.go` | `DispatchReminders` (the reminder job), `DispatchResult`, `remind` (one reminder), `reminderLimit` (15 s), `reminderSendLimit` (10 s). |

## The use cases

| Use case | Ports | Tx | Execute |
|---|---|---|---|
| `SolveHistory` | `UserRepo`, `SolveRepo` | — | `(ctx, discordID, p) (SolveHistoryResult, error)`. `GetUser`, then `RecentSolveTimes(…, 15)`, then `AverageOf` of 5 and 12 over that list. `Ao5`/`Ao12` are `*solve.Mean`, nil when there are fewer solves. |
| `ShowPersonalBests` | `UserRepo`, `StatsRepo` | — | `(ctx, discordID, p) (PersonalBestsResult, error)`. `GetUser`, then `GetUserStat`: the stored bests, not recomputed. |
| `DeleteSolve` | `TxManager` | Yes | `(ctx, DeleteSolveInput) error`. `EnsureUser` → `ownedSolve` → `DeleteSolveTime` → `recomputeBests`. |
| `AdjustSolve` | `TxManager` | Yes | `(ctx, AdjustSolveInput) (AdjustSolveResult, error)`. `EnsureUser` → `ownedSolve` → `WithPlus2` or `WithDNF` → `UpdateSolveTime` → `recomputeBests`. Returns the solve before and after. |
| `GetScramble` | `ScrambleSource` | — | `(ctx, p) (Scramble, error)`. Passes `One` through. |
| `GetSessions` | `ScrambleSource` | — | `(ctx, p, n) ([]string, error)`. `p.CheckSessions(n)` first, so a refused count never reaches the Scrambler, then `Many`. The handler checks the cap too, before it defers, so its refusal stays ephemeral (scrambler.md). |
| `GetTrainerCase` | `TrainerSource` | — | `(ctx, set, caseID) (TrainerCase, error)`. Passes `Case` through; an empty `caseID` is a random case. The handler checks the case first (router.md, "The trainer"). |
| `SolveScramble` | `SolutionSource` | — | `(ctx, p, scramble) (SolveScrambleResult, error)`. `puzzle.CleanMoves`, then `Solution`. Returns the cleaned scramble with its solution, empty when there is nothing to solve. A refused scramble is a `*MovesError`. |
| `CheckSolution` | `SolutionChecker` | — | `(ctx, CheckSolutionInput) (solved bool, error)`. Cleans the scramble and the solution (`checkableMoves`), then `Check`. Curly apostrophes become plain (`puzzle.CleanMoves`), and a long dash becomes `--`, in case a phone turned a megaminx's `R--` into one. For Square-1 any spacing works: `(-3, 0)/(-1, 0)` becomes `(-3,0) / (-1,0)`, since the Scrambler takes every space for the end of a move. Moves it refuses are a `*MovesError`. |
| `Leaderboard` | `MemberSource`, `ChallengeRepo`, `Clock` | — | `(ctx, guildID) (LeaderboardResult, error)`. Today is `challenge.DateFor(clock.Now())`, read **before** the member list, so a fetch that runs past midnight UTC still shows the day the command was used. Then `GuildMembers`, then `Leaderboard(day, MemberIDs)`, then `challenge.Rank`. A member-source error returns before any query. No `UserRepo`: the query joins `users` itself. The `MemberSource` is the discord adapter's `MemberCache` (router.md, "Server members"). |
| `RecordSolve` | `TxManager` | Yes | `(ctx, RecordSolveInput) (RecordSolveResult, error)`. `EnsureUser` → `InsertSolveTime` → `GetUserStat` (the bests before) → `recomputeBests` → for a daily, `InsertDailySolve(in.DailyDate)`. Returns the solve's ID, the new-best flags (faster than the stored best, or none stored; never for a DNF or a DNF average; equal is not new), the 3x3 level a new best Ao12 reached (`NewLevel`, zero for none) and the current Ao5/Ao12 from the history `recomputeBests` read. `in.DailyDate` comes from the timer, the date of the scramble it was shown with; zero for a solve that isn't a daily one. `challenge.ErrAlreadyEntered` rolls everything back. See `timer.md`. |
| `StartDaily` | `UserRepo`, `ChallengeRepo`, `ReminderRepo`, `Clock` | — | `(ctx, discordID) (StartDailyResult, error)`. Today is `challenge.DateFor(clock.Now())`, read once. `GetUser`; with a row, `GetDailySolve(today)`, and an entry returns `Entered` and the `Entry` with nothing else read. Then `GetDailyScramble(today)`: none returns `ErrNoDailyScramble`. Then `OfferReminder`: true with no user row, otherwise `GetDailyReminder` and true when it finds none, on or off (router.md, "The daily challenge"). The entry is checked before the scramble, as in Python. Writes nothing: the user row comes with the first Confirm. A failed read, the reminder's included, is returned. |
| `SetReminder` | `TxManager` | Yes | `(ctx, SetReminderInput) (reminder.Schedule, error)`. `reminder.ParseSchedule` **before** the transaction: a bad time or zone returns `reminder.ErrInvalidTime` or `ErrInvalidTimezone` with nothing opened or written, not even the user row. Then `EnsureUser` → `UpsertDailyReminder`, which turns the reminder on and clears the day it was last sent. Returns the schedule, trimmed, for the reply. |
| `ShowReminder` | `UserRepo`, `ReminderRepo` | — | `(ctx, discordID) (reminder.Reminder, bool, error)`. `GetUser`, then `GetDailyReminder`. `ok` is false for no user row or no reminder; an off reminder is returned with `Active` false. |
| `DisableReminder` | `UserRepo`, `ReminderRepo` | — | `(ctx, discordID) (found bool, error)`. `GetUser`, then `DisableDailyReminder`. `found` is false for no user row or no reminder; a reminder already off is found. |
| `GenerateDailyScramble` | `ChallengeRepo`, `ScrambleSource`, `Clock` | — | `(ctx) (GenerateDailyResult, error)`. Today is `challenge.DateFor(clock.Now())`. `GetDailyScramble(today)`: found returns `Created: false` without calling the Scrambler. Otherwise `One(challenge.Puzzle)`, then `InsertDailyScramble` (`ON CONFLICT DO NOTHING`), whose `inserted` is `Created`. A Scrambler error (wrapping `ErrScramblerUnavailable`) writes nothing. |
| `DispatchReminders` | `ReminderRepo`, `ChallengeRepo`, `Notifier`, `Clock` | — | `(ctx) (DispatchResult, error)`. Reads the clock once, then `ActiveDailyReminders`. At the first due one (`Schedule.IsDue`), `GetDailyScramble(today)`: while today's challenge isn't written, every due reminder is `Deferred`, unmarked. Otherwise each due one (`remind`), under its own context that shutdown doesn't cancel (`reminderLimit`, 15 s): `GetDailySolve` on the **UTC challenge date** (14.11), then `RemindDaily` unless the user has played, within `reminderSendLimit` (10 s), **then** `MarkReminderSent` with the user's local date, after every outcome but a 429 (the owner's choice: mark after sending). A failed read sends and marks nothing; a failed mark after a sent DM means the DM goes again at the next check. A 429 (`ErrRateLimited`) leaves it unmarked (`Deferred`) and stops the check; a timeout is marked (`Failed`) and stops it; `Halted` says why. Counts `Due`, `Sent`, `AlreadyPlayed`, `Unreachable` (`ErrRecipientUnreachable`), `Deferred`, collects `Failed` (each naming the reminder) and `BadIDs`; the error is only a failed first read or challenge lookup. Checks ctx only before starting a reminder. No transaction of its own (jobs.md). |
| `EnableLevelRoles` | `LevelRoleRepo`, `LevelRoleManager`, a lock | — | `(ctx, guildID) (EnableLevelRolesResult, error)`. Creates the roles that are missing, each stored before the next. `ErrMissingPermission` before anything is created, `ErrTooManyRoles` with `Created` so far. |
| `DisableLevelRoles` | the same | — | `(ctx, guildID) (DisableLevelRolesResult, error)`. Deletes and forgets each role, then the rows about the server's members. |
| `SyncLevelRoles` | `LevelRoleRepo`, `MemberRoleManager`, `GuildRoleSource`, `Clock` | — | `(ctx, SyncLevelRolesInput) (SyncLevelRolesResult, error)`. Gives the user the role of their level in every server that is on. Runs after a reply, never in a transaction. The one use case with state of its own (whose check is running, which servers and roles are left alone), so there is only one. See `level-roles.md`. |

A read use case reports a user with no row as `Registered: false` (or `ok` false), with no error. It never creates the row: only writes do.

## Writes

- **`EnsureUser` comes first** in the transaction. Its upsert locks the user's row until the transaction ends, so one user's writes run one at a time, and the full-history recompute can't miss a solve committed alongside it (see `UserRepo` in `ports.go`).
- **A refusal rolls everything back.** `ErrSolveNotFound`, `ErrNotYourSolve`, `solve.ErrAlreadyPlus2` and `solve.ErrPlus2OnDNF` are returned from inside `WithTx`. `pgx.BeginFunc` rolls back and returns `fn`'s error as it is, so the handler matches them with `errors.Is`. The rollback includes `EnsureUser`: a user with no row who tries `/delete_time` is told the ID doesn't exist and is left with no row.
- **The `+2` guards are the domain's.** `AdjustPlus2` calls `Attempt.WithPlus2`, which refuses a second `+2` and a `+2` on a DNF. `AdjustDNF` calls `WithDNF`, which keeps `Raw` and leaves a DNF as it is, so a DNF on a DNF succeeds.
- **`recomputeBests` runs after the change, in the same transaction.** It is the only path that writes bests, so a write that changes a solve can't leave them stale. `RecordSolve` calls it too, and uses the history it returns for the current averages, so they come from the same read.
- **A duplicate daily entry** (`challenge.ErrAlreadyEntered` from `InsertDailySolve`, which uses `ON CONFLICT DO NOTHING` so the transaction stays usable) is returned from inside `RecordSolve`'s transaction, so the solve saved before it is rolled back too.
- **An unknown `AdjustOp`** is an error from inside the transaction, so nothing is written.
- **`SetReminder` checks its input before the transaction**, since a bad time or zone needs nothing from the database. The domain's `ParseSchedule` is the one validator, for the forms and for rows read back.
- **`DisableReminder` writes with no transaction and no `EnsureUser`** (Build Plan 5). It is a single `UPDATE`, and a user with no row has no reminder to turn off, so creating the row would be wrong. It reads the user with `GetUser` and stops there if there is none.
- **So does `DispatchReminders`**, whose only write is `MarkReminderSent`, one `UPDATE` per due reminder after its DM, for users who already have a row (their reminder joins it). A transaction around a reminder would hold it open across a Discord call. The mark comes after the DM (the owner's choice): a failed mark can send the DM again at the next check, but nothing needs undoing after a rate limit (jobs.md).
- **The level role use cases write with no transaction either.** Each write is one statement that follows a call to Discord, and a transaction would be held open across that call. A run that is cut short is finished by the next one (`level-roles.md`).

## Adding a use case

1. A file named after the use case, with the struct, a `New…` constructor taking the narrowest ports it needs (or `TxManager` for a write), and `Execute`.
2. A write: `uc.tx.WithTx(ctx, func(tx Store) error { … })`, `EnsureUser` first, sentinel errors for refusals.
3. A small interface for it in `app/endpoints/command/command.go` (`Deps`), and the wiring in `cmd/main.go`.
4. Tests with the fakes below.

## Testing

```sh
go test ./app/usecase/
```

No database: every port is a fake (Build Plan 11: assert results and transaction counts, not SQL). The two transaction properties the writes rely on are tested once, against a real PostgreSQL, in the adapter's `TestTxManager`: `fn`'s error comes back for `errors.Is`, and everything the transaction wrote, `EnsureUser`'s row included, is rolled back. `RecordSolve`'s duplicate daily entry needs no database test of its own (decided in the phase 5 plan): `daily_solve_test.go` already shows that a second `InsertDailySolve` returns `ErrAlreadyEntered` and leaves the transaction usable, and `TestTxManager` that returning it rolls everything back.

| File | Covers |
|---|---|
| `mock_test.go` | `fakeStore`: users, solves, stats, daily entries, daily challenges (`dailies`) and reminders in maps (`InsertSolveTime` dates a solve after every earlier one, as `now()` does; `InsertDailySolve` refuses a second entry for a day with `ErrAlreadyEntered`; `UpsertDailyReminder` keeps a reminder's ID, turns it on and clears its last-sent day, as the adapter does; `reminderErr` makes every reminder method fail); the history sorted newest first as the adapter sorts it; every call recorded in order. It embeds a nil `Store`, so a method the fake doesn't implement panics instead of passing silently. `fakeTx`: counts transactions, and puts the maps back when `fn` fails, as a rollback does. Helpers `secs`, `start`, `addUser`, `addSolve`, `show`, `schedule`. `fakeMemberSource`, and `fakeChallenges` (only `Leaderboard`; it embeds a nil `ChallengeRepo`). |
| `solve_history_test.go` | No user row; 0, 4, 5, 12 and 16 solves: at most 15 shown, newest first, averages appear at 5 and 12 and come from the latest solves; another puzzle's solves never shown; a DNF average. |
| `personal_bests_test.go` | No user row; no stats row (every best nil); the stored bests returned as they are, with no recompute. |
| `delete_solve_test.go` | Deleting the best single lowers it to the next one, in one transaction, `EnsureUser` first, the name refreshed; deleting the last solve stores all-nil bests; not found and someone else's solve: nothing written, the new user row rolled back. |
| `adjust_solve_test.go` | `+2` and DNF on a finished solve, DNF on a `+2` and on a DNF: `Raw` kept, bests recomputed, one transaction; a second `+2`, a `+2` on a DNF, not found and someone else's: nothing written; an unknown `AdjustOp`. |
| `scramble_test.go` | Both use cases pass the source's answer and errors through (`fakeScrambleSource`); `GetSessions` refuses over the cap, zero and a puzzle it doesn't offer without calling the source. |
| `check_solution_test.go` | The checker gets the puzzle and both texts with plain apostrophes, a megaminx's line breaks kept (`fakeSolutionChecker`); long dashes, and a Square-1's spacing, in either text; solved and not solved; a `*MovesError` and an outage come back as they are. |
| `get_trainer_case_test.go` | The source's answer and errors passed through (`fakeTrainerSource`). |
| `leaderboard_test.go` | Standings ranked (a `+2` counts, DNFs last); the server's name and member IDs passed through; the day is the UTC date (20:00 at UTC-8 queries the next day); no entries; a member-source failure makes no query; a query failure. |
| `record_solve_test.go` | New-best flags in 11 cases (the first solve, faster, slower, equal, a new Ao5 without a new single, the first Ao5 and Ao12, a +2 with its 2 s, a DNF, a DNF average), the current averages, the solve stored with its raw time and penalty apart and newest, the stored bests equal to `BestsFrom` over the whole history, one transaction with `EnsureUser` first; a new user's row; a daily entry for the timer's date; a duplicate daily: `ErrAlreadyEntered`, the solve and bests rolled back; another day's entry doesn't block. Helpers `timed`, `done`, `plus2`, `dnf`, `storeWithHistory`. |
| `solve_scramble_test.go` | Curly apostrophes made plain for the source and in the result; a `*MovesError` and an outage passed through (`fakeSolutionSource`). |
| `start_daily_test.go` | At 20:00 in UTC-8 (already the next UTC day): today's challenge, not yesterday's; the offer with no user row (only `GetUser` and `GetDailyScramble` called), no reminder, a reminder on, a reminder off; yesterday's entry doesn't block; today's entry returned with nothing else read; no scramble today, with and without a user row (no reminder read); a failure of each of the four reads returned (`failingStore`, a `fakeStore` whose named read fails). |
| `set_reminder_test.go` | A new user's reminder stored on, in one transaction with `EnsureUser` first, the schedule trimmed; a bad time and a bad zone: their own error, no transaction, no call, no user row; a failed save rolls back the new user row. |
| `show_reminder_test.go` | No user row (only `GetUser` called), no reminder, on, off; never writes. |
| `disable_reminder_test.go` | No user row (`DisableDailyReminder` never called, no row created), no reminder, found: turned off with its time and zone kept. |
| `generate_daily_test.go`, `dispatch_reminders_test.go` | The two job use cases: see `jobs.md`, "Testing". The fakes `InsertDailyScramble`, `ActiveDailyReminders` (`badReminders`), `MarkReminderSent` (`markErr`, and `onMark`, which runs first so a test can cancel the check mid-mark) and `fakeNotifier` are in `mock_test.go`; `racingStore` (a read that misses a challenge stored meanwhile) in `generate_daily_test.go`. |
| `enable_level_roles_test.go`, `disable_level_roles_test.go`, `sync_level_roles_test.go` | See `level-roles.md`, "Testing". The fakes `fakeLevelRoleRepo`, `fakeLevelRoleManager` and `fakeMemberRoles` (several servers, with failures and delays) are in `mock_test.go`. |
| `usecase_test.go` | The import guard. |
