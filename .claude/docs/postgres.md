# PostgreSQL adapter (`app/adapter/postgres`) and the data copy (`cmd/migratedata`)

`app/adapter/postgres` is the bot's only database code. One `Client` runs every query; its methods take and return domain types (`app/domain`), so nothing above the adapter sees a row. `cmd/migratedata` is a separate binary that copies production data out of Azure SQL once, at cutover.

Fixed choices:
- One `Client`, one query file per table, method names that include the table (`InsertSolveTime`, not `Insert`).
- A `+2` is never folded into `raw_cs`.
- Every list of attempts is newest first: `ORDER BY solve_at DESC, time_id DESC`.
- Bests are written only after `solve.BestsFrom` over the whole history (the use case's job), never updated one solve at a time.
- Tests run against a real PostgreSQL.

## Files

| File | Contents |
|---|---|
| `sqlclient.go` | `NewPool` (pool settings, startup ping), `Client`, `NewClient`, `WithTx`, `TxManager`, `collectOne`, the `usecase.Store` compile-time check. |
| `model.go` | One row struct per table with `db` tags, each with a `toDomain` method; `attemptFrom`; the centisecond and date converters. |
| `user.go` | `GetUser`, `GetUsersByDiscordIDs`, `EnsureUser`. |
| `solve_time.go` | `InsertSolveTime`, `RecentSolveTimes`, `AllSolveTimes`, `GetSolveTime`, `UpdateSolveTime`, `DeleteSolveTime`. |
| `user_stat.go` | `GetUserStat`, `UpsertUserStat`. |
| `daily_scramble.go` | `GetDailyScramble`, `InsertDailyScramble`. |
| `daily_solve.go` | `GetDailySolve`, `InsertDailySolve`, `Leaderboard` (and its `standingRow`). |
| `daily_reminder.go` | `UpsertDailyReminder`, `GetDailyReminder`, `DisableDailyReminder`, `ActiveDailyReminders` (and its `activeReminderRow`), `MarkReminderSent`. |
| `level_role.go` | `GetLevelRoles`, `UpsertLevelRole`, `DeleteLevelRole`. |
| `level_role_member.go` | `GetLevelRoleState` (and its `levelRoleStateRow`), `UpsertLevelRoleMember`, `MarkLevelRoleMemberUnfinished`, `DeleteLevelRoleMember`, `DeleteLevelRoleMembers`. |
| `command.go` | `LogCommand`. |
| `migrate.go` | `Migrate`, used by `cmd/migrate` and the tests. |

## Methods

| Method | Returns | Notes |
|---|---|---|
| `GetUser(discordID)` | `user.User, ok` | |
| `GetUsersByDiscordIDs(ids)` | `map[int64]user.User` | Keyed by Discord ID. Unknown IDs are left out. |
| `EnsureUser(discordID, name)` | `user.User` | One `INSERT … ON CONFLICT DO UPDATE … RETURNING`: no first-time race. Locks the user's row until the transaction ends (see Transactions). |
| `InsertSolveTime(userID, p, a)` | `time_id` | A zero `a.At` records the database's `now()`. Refuses the zero `Puzzle`. |
| `RecentSolveTimes(userID, p, limit)` | `[]solve.Attempt` | Newest first. |
| `AllSolveTimes(userID, p)` | `[]solve.Attempt` | Newest first, no limit: the history `BestsFrom` and `AverageOf` both take. Same query as `RecentSolveTimes` with `LIMIT NULL`, which PostgreSQL treats as no limit. |
| `GetSolveTime(timeID)` | `Attempt, userID, Puzzle, ok` | For `/adjust_time` and `/delete_time`, which check the owner. |
| `UpdateSolveTime(timeID, a)` | | Writes `raw_cs` and `penalty` only. Fails if the solve is gone. |
| `DeleteSolveTime(timeID)` | | Fails if the solve is gone. |
| `GetUserStat(userID, p)` | `solve.PersonalBests` | No row reads as every best nil. |
| `UpsertUserStat(userID, p, b)` | | Writes all three bests; a nil best writes NULL, so a best a deleted solve took away is cleared. |
| `GetDailyScramble(d)` | `challenge.Daily, ok` | |
| `InsertDailyScramble(daily)` | `inserted bool` | `ON CONFLICT (scramble_date) DO NOTHING`: a second scramble for a day changes nothing and reports `false`. The boot backfill and the midnight job can't collide. |
| `GetDailySolve(userID, d)` | `challenge.Entry, ok` | `Entry.Attempt.ID` stays 0 (Build Plan 14.12). |
| `InsertDailySolve(userID, d, a)` | | A second entry for the day returns `challenge.ErrAlreadyEntered` (wrapped; use `errors.Is`). |
| `Leaderboard(d, discordIDs)` | `[]challenge.Standing` | Today's entries joined to `users` on `discord_id = ANY($2)`: one array parameter, whatever the server's size. A `LEFT JOIN` on `user_stats` for `level.Puzzle` gives each user's best Ao12, which becomes `Standing.Level`; the table is unique on user and puzzle, so it adds no rows, and a user without one keeps their entry. Unordered: sort with `challenge.Rank`. |
| `UpsertDailyReminder(userID, s)` | | Also sets `is_active = true` and `last_sent_date = NULL`, so a changed reminder can fire today. The zero `Schedule` fails the `reminder_time` CHECK. |
| `GetDailyReminder(userID)` | `reminder.Reminder, ok` | On or off. Fails if the stored schedule no longer parses. |
| `DisableDailyReminder(userID)` | `found bool` | |
| `ActiveDailyReminders()` | `[]reminder.Active, badIDs` | Joined to `users` for the Discord ID. A row whose stored time or zone no longer parses is skipped and its ID returned, for the dispatcher to log: the adapter has no logger, and one bad row mustn't stop the rest. |
| `MarkReminderSent(reminderID, localDay)` | | `localDay` is the user's local date, `Schedule.LocalDate(now)`, not the UTC date. Unconditional; the reminder job calls it after the DM. |
| `GetLevelRoles(guildID)` | `map[level.Level]int64` | The role of each level. Empty when level roles are off. |
| `UpsertLevelRole(guildID, l, roleID)`, `DeleteLevelRole(guildID, roleID)` | | |
| `GetLevelRoleState(discordID)` | `usecase.LevelRoleState` | One query after every 3x3 solve: the best Ao12 for `level.Puzzle`, and every server that is on, one row each, with its roles as arrays and the user's `level_role_members` row. No servers for a user with no row. |
| `UpsertLevelRoleMember(userID, guildID, roleID, at)` | | `roleID` 0 writes NULL: not a member at that time. Writes nothing for a server without level roles, so a check still running during `/level_roles off` leaves no row behind. Clears `unfinished`. |
| `MarkLevelRoleMemberUnfinished(userID, guildID, at)` | | Before the user's roles change. Keeps the role stored, or makes a row without one (`at` is its `checked_at`). Writes nothing for a server without level roles either. |
| `DeleteLevelRoleMember(userID, guildID)`, `DeleteLevelRoleMembers(guildID)` | | One user in a server, or all of them. |
| `LogCommand(name)` | | `command_log` and the monthly `command_track` count, in one statement. |

## Conversions

All in `model.go`. Every read goes through a row struct and its `toDomain`.

| Column | Write | Read |
|---|---|---|
| Times (`raw_cs`, the three bests) | `toCS(d)`: `int(d / solve.Centisecond)` | `fromCS(cs)`; an attempt is built by `attemptFrom` with `solve.NewAttempt`, like every attempt (a stored time is whole centiseconds, so nothing is truncated) |
| Nullable bests | `toNullCS`: nil writes NULL | `fromNullCS`: NULL reads as nil |
| `penalty` | `a.Penalty.String()` | `solve.ParsePenalty` (strict) |
| `puzzle_type` | `p.Key()` | `puzzle.Parse` |
| `date` columns | `toPGDate(d)`: midnight UTC | `fromPGDate(t)`: `civil.DateOf(t.UTC())`, so a value shown in another zone still gives the stored date |
| `last_sent_date` (nullable) | `toPGNullDate`: the zero `Date` writes NULL. It must not go through `toPGDate`: `time.Date(0, 0, 0, …)` is 30 November 2 BC | `fromPGNullDate`: NULL reads as the zero `Date`, "never" |
| `reminder_time`, `timezone` | `s.Time()`, `s.Timezone()` | `reminder.ParseSchedule` |

Compare a read-back `Reminder` field by field with `Schedule.Equal`, never `==` (`domain.md`, `reminder`). A scanned `timestamptz` comes back in the local zone: compare times with `Equal`.

## Transactions

- **`c.WithTx(ctx, func(tx *Client) error)`** commits on nil and rolls back on an error or a panic. A nested `WithTx` is a savepoint.
- **`c.TxManager()`** gives the same as `usecase.TxManager`. `usecase.TxFunc` adapts the callback's `*Client` to `usecase.Store`, since Go won't let a `func(*Client) error` parameter stand for a `func(Store) error` one. `cmd/main.go` wires it when the first use case lands (Build Plan 14.7, settled).
- **A write use case calls `EnsureUser` first.** Its `ON CONFLICT DO UPDATE` takes a row lock on the user that lasts until the transaction ends. Two writes by one user (say, two timers confirmed at once) then run one after the other. Under `READ COMMITTED` each statement sees what committed before it started, so the second transaction's `AllSolveTimes` includes the first one's solve. Without the lock, both could recompute the bests from histories that miss the other's solve, and the last to commit would store stale bests.
- **Expected duplicates are skipped, not caught.** A unique violation aborts a PostgreSQL transaction: every later statement fails until rollback. So `InsertDailySolve` and `InsertDailyScramble` use `ON CONFLICT DO NOTHING` and look at the row count. `TestInsertDailySolveTwice` runs a query after the refused entry to prove the transaction is still usable.

## Tests

```sh
TEST_DATABASE_URL='postgres://postgres:dev@localhost:5432/cubecrafter?sslmode=disable' go test ./app/adapter/postgres/ ./cmd/migratedata/
```

Without `TEST_DATABASE_URL`, only `model_test.go` (and migratedata's transform and check tests) run.

- **`TestMain`** takes the advisory lock `testDBLock`, then migrates up, down and up, so every down migration is checked.
- **`newTestClient`** truncates every table.
- **The lock:** `cmd/migratedata` takes the same lock. `go test ./...` runs packages in parallel, and without it one package would truncate or drop the other's tables mid-test.

| File | Covers |
|---|---|
| `model_test.go` | No database. Centiseconds both ways and nil; dates both ways, a UTC midnight shown in New York; zero date ↔ NULL; `toDomain` for a solve (and a bad penalty or puzzle), a daily entry (`Attempt.ID` 0) and a reminder (and a bad zone). |
| `user_test.go` | Get, rename on a second `EnsureUser`, 50 concurrent first-time calls make one row, lookup by many Discord IDs. |
| `solve_time_test.go` | Insert and get back with the +2 outside `raw_cs`; `now()` for a zero `At`; the zero `Puzzle` refused; newest first with a `solve_at` tie broken by `time_id`, the limit, other users and puzzles excluded; update; delete; both fail on a missing solve. |
| `user_stat_test.go` | No row is no bests; upsert, then a second upsert that clears a best; one row per user and puzzle. |
| `daily_scramble_test.go` | Get, insert, a second insert for the day changes nothing. |
| `daily_solve_test.go` | Get and insert; another day is separate; a second entry is `ErrAlreadyEntered` and the transaction stays usable; the leaderboard over 3,000 member IDs, with another day and a non-member excluded, sorted by `Rank`; the level from the 3x3 Ao12 only, and none for a user with no stats or only 4x4 ones. |
| `daily_reminder_test.go` | The documented reminder rules: new reminder never sent (NULL), `MarkReminderSent` stores that very date (checked as text), disable, upsert again re-activates and clears `last_sent_date`; the zero `Schedule` refused; disable with none; `ActiveDailyReminders` leaves out a disabled one and reports a bad zone. |
| `sqlclient_test.go` | `WithTx` rollback, commit and savepoint; the same through `TxManager`. |
| `level_role_test.go`, `level_role_member_test.go` | A role replaced, forgotten, kept apart per server, and refused twice. The state with a role given, not a member and never checked, the 3x3 Ao12 only, another user, no user row; deletes; nothing stored for a server that is off; 150 servers. |
| `command_test.go` | `LogCommand` counts per month. |

## `cmd/migratedata`

A one-shot binary, the only code importing `github.com/microsoft/go-mssqldb`. The source is `config.yaml`'s `azure_sql:` section, the target its `postgres:` section. The connection is always encrypted and verifies the server's certificate. A local SQL Server container has a self-signed one, so its ping fails with `x509: certificate signed by unknown authority`; for it, and never for Azure, set `azure_sql.trust_server_certificate: true`.

| Subcommand | Reads | Writes | Does |
|---|---|---|---|
| `check` | Azure SQL | nothing | Prints `CURRENT_TIMEZONE()`, every table's count, `DuelMatches` (not copied, 14.2), every row `copy` would stop at, and, marked `skipped:`, every duplicate `copy` would skip. Exits 1 if any row would stop it; duplicates alone don't. |
| `copy` | both | PostgreSQL | One transaction: refuse unless at the latest migration and not dirty; `TRUNCATE … RESTART IDENTITY`; `CopyFrom` per table in key order, streamed, skipping duplicates with a warning each; each identity moved past its maximum with `setval`; then verify row counts and each user's `raw_cs` sums against the rows the source keeps. Commits only if everything passes, so a failed run leaves PostgreSQL as it was. Logs each table's rows, duplicates skipped and time, and the total: **the total is the cutover write freeze.** |
| `parity` | PostgreSQL | `parity-report.csv` | For every (user, puzzle) with solves or stats, `solve.BestsFrom(AllSolveTimes)` against the copied `user_stats`. Prints a summary and writes one CSV line per difference; a 0.01 s average difference is marked as the rounding edge (Build Plan 11). The report is for sign-off and doesn't fail the run. The file is gitignored: it holds user IDs. |

`check` and `copy` share one set of transforms (`transform.go`, one function per table, and `tables.go`). So `check` is exactly a dry run of `copy`.

| Source | Target | Rule |
|---|---|---|
| `SolveTimes.SolveTime` `DECIMAL(10,2)` | `raw_cs` | Cast to text in SQL and parsed exactly, no float. Minus 200 where the status is `+2`. |
| `DailySolves.SolveTime` `FLOAT` | `raw_cs` | Rounded to the centisecond, half away from zero, as T-SQL's `ROUND`. Minus 200 where `+2`: the old timer folded the +2 into both tables. |
| `SolveStatus` NULL | `penalty` | `Completed`. Any other unknown string is refused. |
| `UserStats` bests | `best_*_cs` | Parsed exactly; already include the +2, like `Effective`. Copied as stored. |
| `CommandTrack.UsageMonth` `MM-yyyy` | `usage_month` | `yyyy-MM`. |
| `CommandLog.UseTime` `DATE` | `used_at` | Midnight UTC. Production's column is `UseTime` (the Python repo's `sql_tables/CommandLog.sql` says `UserTime`), and it and `CommandName` allow NULL: a NULL in either is refused. |
| Every `DATETIME`/`DATE` | `timestamptz`/`date` | Wall clock read as UTC. |
| `DailyReminders` | as is | Refused if `ParseSchedule` refuses it: the bot could never fire it. |
| `SolveTimes` DNF that was a `+2` | `raw_cs` | Keeps its 2 s: the row can't be told from any other DNF. Accepted (14.10): the bot shows the same time as before, and a DNF's time counts nowhere. |

Refused rows (`check` lists all, `copy` stops at the first): `UserID` NULL in `SolveTimes` or `DailySolves`; `CommandName` or `UseTime` NULL in `CommandLog`; an unknown status or puzzle; a `+2` under 2.00 s; a reminder time or zone that doesn't parse; a month not in `MM-yyyy`.

Duplicates (`check` lists them as `skipped:`, `copy` skips each with a warning): a second scramble for a date, or a second daily entry by a user on a day. The new unique keys would refuse them, and the old tables have none. The row with the lowest id is kept (14.9): the first entry is the attempt the one-per-day rule allowed, and the old bot's reads (no `ORDER BY`, through an index that orders equal keys by id) almost certainly showed the lowest id. The source reads every table `ORDER BY` its id, so the trackers in `tables.go` see the lowest first. A skipped row is a `*duplicate`, which embeds `problem` but doesn't match `isProblem`.

Verification is independent of the transform: the source side counts and sums with T-SQL (`ROUND(SolveTime * 100, 0)`, minus 200 per `+2`), the target side with `count(*)` and `sum(raw_cs)`. The source drops the duplicates itself, with `ROW_NUMBER() OVER (PARTITION BY key ORDER BY id)` (`keptRows` in `source.go`), so a tracker that kept the wrong entry shows up as a sum difference.

Tests use `fakeSource` (`mock_test.go`), an in-memory Azure SQL whose `RawSums` works its sums out from floats rather than through the transform under test, and whose `Kept` drops duplicates by lowest id whatever the row order (`lowestPer`), rather than through the trackers:
- `transform_test.go` (no database)
- `check_test.go` (no database): a clean source, one row of every refused kind, and duplicates listed as skipped but not counted as problems
- `copy_test.go`: every table copied, ids kept and identities moved on; duplicates skipped with the lowest id kept and verify passing; a refused row, a count mismatch and a sum mismatch each roll back to the earlier copy; an old migration version refused
- `parity_test.go`: a match, the rounding edge, a stored best the history can't give, a user with solves and no stats row

### Rehearsal (needs a restored Azure SQL snapshot)

A local dress rehearsal against a seeded SQL Server container, with every expected output, is the vault note `Testing/Phase 2 Test Plan.md` (scripts in `Testing/Phase 2 SQL/`).

1. Fill `azure_sql:` in `config.yaml` with the restored database, and `postgres:` with an empty database migrated by `go run ./cmd/migrate up`.
2. `go run ./cmd/migratedata check`: fix or decide on every refused row; the `skipped:` duplicates need nothing (14.9). Confirm the time zone is UTC.
3. `go run ./cmd/migratedata copy`: note the total time.
4. `go run ./cmd/migratedata parity`: review `parity-report.csv` and sign off each difference.

## Not built yet

- The rehearsal itself.

Every method above now has its use case (usecase.md): phase 6 added the last two, `GenerateDailyScramble` (`GetDailyScramble`, `InsertDailyScramble`) and `DispatchReminders` (`ActiveDailyReminders`, `GetDailyScramble`, `GetDailySolve`, `MarkReminderSent`), with no new query. The `Notifier` port came with them, implemented by `job.DMReminder` over `discord.Service.SendDM` (jobs.md).
