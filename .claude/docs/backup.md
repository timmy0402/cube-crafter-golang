# Database backups (`deploy/lightsail/backup.sh`)

Once a day a systemd timer dumps the database, checks that the dump can be read back, and uploads it. A monitoring service raises an alert when a run fails or never happens.

This repo is public, so this page covers only the code. The setup, the settings and **how to restore** are in the owner's private vault, `Build/Backup Runbook`. Read that before restoring anything.

## Files

| File | What |
|---|---|
| `deploy/lightsail/backup.sh` | The backup itself. Its settings come from the environment; the header lists them |
| `deploy/lightsail/cubecrafter-backup.service` | Runs it, with the time limit and the retries |
| `deploy/lightsail/cubecrafter-backup.timer` | The schedule |
| `.github/workflows/backup.yml` | Checks and installs the three |

The workflow runs when a push to `main` changes one of these files, or by hand from the Actions tab. It checks them with ShellCheck and `systemd-analyze verify`, then waits for the owner's approval, as a deploy does. It is separate from `ci.yml`, so a change to the backup doesn't restart the bot: such a push asks for two approvals, **Backup** (approve) and **CI**'s deploy (reject, unless the bot changed too).

An install never runs a backup and never switches the timer on or off. A timer that is on follows a changed schedule at once. The monitoring service holds the schedule too, so change it there with it.

## How a run works

1. Ping the monitoring service: started.
2. `pg_dump --format=custom` inside the database's container, into a temporary folder. It reads one consistent snapshot and blocks no reader or writer, so the bot keeps running.
3. Check: `pg_restore -f /dev/null` reads the whole dump back, then the rows of `users` and `solve_times` in it are counted and logged. A dump with none in either is refused.
4. Upload it, with the AWS CLI in a container.
5. Ping with the exit status (0 is a success) and delete the temporary folder.

## Choices worth keeping

- **Beside the bot, not in it.** The bot's image is distroless and has no `pg_dump`. The database container's own `pg_dump` always matches the server's version.
- **Rows are counted, not looked up in the table list.** `pg_dump` lists `TABLE DATA` for an empty table too, so the list can't tell an emptied table from a full one. The check only catches a table with no rows at all: one that lost most of them still passes, but the counts are logged.
- **The `INT` and `TERM` traps.** A run that systemd stops at its time limit must report a failure. Without the traps the `EXIT` trap would see the status of the last finished command.
- **Retries:** a failed run is tried again after 5 minutes, at most 3 tries an hour. Each failed try raises the alert, and a later success clears it.
