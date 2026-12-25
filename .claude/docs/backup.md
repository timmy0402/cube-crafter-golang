# Database backups (`deploy/lightsail/backup.sh`)

Once a day, at 03:30 UTC, a systemd timer on the Lightsail instance dumps the production database, checks that the dump can be read back, and uploads it to a private S3 bucket. Dumps are kept 90 days. Healthchecks.io raises an alert when a run fails or never happens.

Lightsail's automatic snapshots (the latest 7 daily ones) stay on. The two cover different losses:

| | Snapshot | Dump |
|---|---|---|
| Brings back | The whole machine, its settings files included | The database, one table, or some rows |
| Reaches back | 7 days | 90 days |
| If the instance is deleted | Automatic snapshots go with it; only manual ones stay | Not affected |

**Not in a dump:** the bot's settings (the tokens and the database password) and the database role. The settings are in AWS Secrets Manager (`config.md`), so losing the instance doesn't lose them. Until that setup is done they are only in `config.yaml` on the instance and in its snapshots.

## Files

| File | On the instance |
|---|---|
| `deploy/lightsail/backup.sh` | `/usr/local/bin/cubecrafter-backup` |
| `deploy/lightsail/cubecrafter-backup.service` | `/etc/systemd/system/` |
| `deploy/lightsail/cubecrafter-backup.timer` | `/etc/systemd/system/` |
| (not in the repo) | `/etc/cubecrafter-backup/backup.env`, `root:root`, 0600 |

`.github/workflows/backup.yml` installs the first three. It runs when a push to `main` changes one of them (or the workflow itself), or by hand from the Actions tab, and it checks them with ShellCheck and `systemd-analyze verify` first. Like a deploy it waits for the owner's approval, since it uses the `shadow` environment's SSH key. It is separate from `ci.yml`, so a change to the backup doesn't restart the bot: such a push asks for two approvals, **Backup** (approve) and **CI**'s deploy (reject, unless the bot changed too).

An install never runs a backup and never switches the timer on or off. A timer that is on follows a changed schedule at once. Change the schedule on Healthchecks.io with it.

## How a run works

1. Ping Healthchecks.io: started.
2. `pg_dump --format=custom` inside `cubecrafter-db`, into a temporary folder only root can read. It reads one consistent snapshot and blocks no reader or writer, so the bot keeps running.
3. Check: `pg_restore -f /dev/null` reads the whole dump back, then the rows of `users` and `solve_times` in it are counted and logged. A dump with none in either is refused.
4. Upload to `s3://<bucket>/db/cubecrafter-<UTC time>.dump`, with the AWS CLI in a container.
5. Ping Healthchecks.io with the exit status (0 is a success) and delete the temporary folder.

Choices worth keeping:

- **On the instance, not in the bot.** The bot's image is distroless and has no `pg_dump`. The database container's own `pg_dump` always matches the server's version.
- **The backup's settings are not in `/etc/cubecrafter`.** Only root may read them, while the deploy's SSH user has to read the bot's `bot.env` there.
- **The key can only add dumps.** Whoever takes over the instance can't read, list or delete the old ones. They could overwrite one whose name they guess, so the bucket keeps versions.
- **Rows are counted, not looked up in the table list.** `pg_dump` lists `TABLE DATA` for an empty table too, so the list can't tell an emptied table from a full one. The check only catches a table with no rows at all: one that lost most of them still passes, but the counts are in the journal (`journalctl -u cubecrafter-backup | grep rows`).
- **The `INT` and `TERM` traps.** A run that systemd stops at its 10-minute limit must report a failure. Without the traps the `EXIT` trap would see the status of the last finished command.
- **Retries:** a failed run is tried again after 5 minutes, at most 3 tries an hour. Each failed try raises the alert, and a later success clears it.

## Setup

### 1. The S3 bucket

S3 console → Create bucket, in the instance's region:

- Block all public access: on. Bucket versioning: **enabled**. Default encryption: SSE-S3.
- Management → Create lifecycle rule, limited to the prefix `db/`:
  - Expire current versions after **90** days.
  - Permanently delete noncurrent versions after **14** days.
  - Delete incomplete multipart uploads after 7 days.

On a versioned bucket, expiring a dump only makes it noncurrent, so it is gone for good after about 104 days. The 14 days are the time you have to recover a dump that was overwritten or deleted.

Don't use the pictures bucket: the bot's key can read every object in that one.

### 2. The IAM user

A Lightsail instance can't be given an IAM role, so the script uses a static key. IAM → Users → Create user (`cubecrafter-backup`, no console access), with this inline policy, then create an access key for it:

```json
{
  "Version": "2012-10-17",
  "Statement": [
    {
      "Effect": "Allow",
      "Action": "s3:PutObject",
      "Resource": "arn:aws:s3:::<bucket>/db/*"
    }
  ]
}
```

### 3. The Healthchecks.io check

Add a check with schedule type Cron, expression `30 3 * * *`, time zone UTC, grace time 1 hour, and at least one notification method. Copy its ping URL (`https://hc-ping.com/<uuid>`). It receives only pings, nothing from the database.

### 4. On the instance

Look first, on the instance:

```sh
lsb_release -ds; systemctl --version | head -1; command -v docker curl; free -h; df -h /; sudo -n true && echo "sudo ok"
```

It needs systemd 244 or later (a `oneshot` service with `Restart=`), about 150 MB of disk for the AWS CLI image, and 256 MB of free memory at most for a few seconds. If `docker` is `/snap/bin/docker`, stop: that Docker can't see `/tmp`, and its service isn't called `docker.service`. Without "sudo ok" the workflow can't install anything: it needs `sudo` with no password.

Install the script and units: push them to `main`, or run the **Backup** workflow from the Actions tab, and approve it.

Then write the settings, which never go through GitHub:

```sh
sudo install -d -m 0700 /etc/cubecrafter-backup
sudo install -m 0600 /dev/null /etc/cubecrafter-backup/backup.env   # first time only: it empties the file
sudo nano /etc/cubecrafter-backup/backup.env
```

`backup.env`, with no quotes and no spaces around `=`:

```sh
BACKUP_BUCKET=<bucket>
HEALTHCHECK_URL=https://hc-ping.com/<uuid>
AWS_ACCESS_KEY_ID=<key id>
AWS_SECRET_ACCESS_KEY=<secret>
AWS_DEFAULT_REGION=<the bucket's region>
```

Try it, and only then switch the timer on:

```sh
sudo systemctl start cubecrafter-backup          # waits until the run ends
journalctl -u cubecrafter-backup -n 30 --no-pager # ends with "== done: s3://…"
sudo systemctl enable --now cubecrafter-backup.timer
systemctl list-timers cubecrafter-backup.timer   # next run: 03:30 UTC
```

Before relying on it: put a wrong bucket name in `backup.env`, start a run, and see that the alert reaches you. Then put the right one back and start another run. After 3 tries in an hour systemd refuses to start it ("start request repeated too quickly"): `sudo systemctl reset-failed cubecrafter-backup` clears that.

## Restoring

Download a dump with your own AWS login (S3 console → the bucket → `db/` → the file → Download): the instance's key can't. A dump holds users' Discord IDs and names, so delete the copy when you are done.

The commands below work in PowerShell and in bash. In Git Bash, run `export MSYS_NO_PATHCONV=1` first.

The row count of every table, used in each case (`counts.sql`):

```sql
SELECT 'users' AS "table", count(*) FROM users
UNION ALL SELECT 'solve_times', count(*) FROM solve_times
UNION ALL SELECT 'user_stats', count(*) FROM user_stats
UNION ALL SELECT 'daily_scrambles', count(*) FROM daily_scrambles
UNION ALL SELECT 'daily_solves', count(*) FROM daily_solves
UNION ALL SELECT 'daily_reminders', count(*) FROM daily_reminders
UNION ALL SELECT 'command_log', count(*) FROM command_log
UNION ALL SELECT 'command_track', count(*) FROM command_track;
```

### A. Look inside a dump, or the restore drill

On the PC, into a throwaway database. It touches nothing in production.

```sh
docker run -d --name cc-restore -e POSTGRES_USER=cubecrafter -e POSTGRES_PASSWORD=dev -e POSTGRES_DB=cubecrafter postgres:18
docker cp <file>.dump cc-restore:/tmp/db.dump
docker cp counts.sql cc-restore:/tmp/counts.sql
docker exec cc-restore pg_restore -U cubecrafter -d cubecrafter --single-transaction /tmp/db.dump
docker exec cc-restore psql -U cubecrafter -d cubecrafter -f /tmp/counts.sql
```

Wait a few seconds after the first command: the database takes that long to start. No output from `pg_restore` means it worked. Clean up with `docker rm -f -v cc-restore`.

### B. Put some rows back

Do case A first, then copy the rows out of the throwaway database. For one user's solves (`47` is their `user_id`):

```sh
docker exec cc-restore psql -U cubecrafter -d cubecrafter -c "\copy (SELECT * FROM solve_times WHERE user_id = 47) TO '/tmp/solves.csv' CSV"
docker exec cc-restore psql -U cubecrafter -d cubecrafter -c "\copy (SELECT * FROM user_stats WHERE user_id = 47) TO '/tmp/stats.csv' CSV"
docker cp cc-restore:/tmp/solves.csv .
docker cp cc-restore:/tmp/stats.csv .
```

Send both files and this script (`put-back.sql`) to the instance with `scp`:

```sql
\set ON_ERROR_STOP on
BEGIN;
CREATE TEMP TABLE old_solves (LIKE solve_times);
CREATE TEMP TABLE old_stats (LIKE user_stats);
\copy old_solves FROM '/tmp/solves.csv' CSV
\copy old_stats FROM '/tmp/stats.csv' CSV
INSERT INTO solve_times SELECT * FROM old_solves ON CONFLICT (time_id) DO NOTHING;
INSERT INTO user_stats (user_id, puzzle_type, best_single_cs, best_ao5_cs, best_ao12_cs)
SELECT user_id, puzzle_type, best_single_cs, best_ao5_cs, best_ao12_cs FROM old_stats
ON CONFLICT (user_id, puzzle_type) DO UPDATE SET
    best_single_cs = LEAST(user_stats.best_single_cs, EXCLUDED.best_single_cs),
    best_ao5_cs    = LEAST(user_stats.best_ao5_cs, EXCLUDED.best_ao5_cs),
    best_ao12_cs   = LEAST(user_stats.best_ao12_cs, EXCLUDED.best_ao12_cs);
COMMIT;
```

```sh
sudo systemctl start cubecrafter-backup   # a dump of the state before the change
docker cp solves.csv cubecrafter-db:/tmp/solves.csv
docker cp stats.csv cubecrafter-db:/tmp/stats.csv
docker cp put-back.sql cubecrafter-db:/tmp/put-back.sql
docker exec cubecrafter-db psql -U cubecrafter -d cubecrafter -f /tmp/put-back.sql
```

It keeps the solves' IDs, skips the ones still there, and never makes a best worse. An average across old and new solves can still be missing from the bests: the bot recomputes them exactly, from the full history, at the user's next write for that puzzle.

### C. Replace the whole database

The dump goes into a new database beside the damaged one, and the names are swapped, so nothing is destroyed. The bot is offline from the first command to the last. Everything written since the dump is lost, unless you put it back from the damaged database as in B.

On the instance, with the dump and `counts.sql` copied there:

```sh
docker stop -t 35 cubecrafter
sudo systemctl start cubecrafter-backup   # a dump of the damaged state too
docker cp <file>.dump cubecrafter-db:/tmp/db.dump
docker cp counts.sql cubecrafter-db:/tmp/counts.sql
docker exec cubecrafter-db createdb -U cubecrafter cubecrafter_restored
docker exec cubecrafter-db pg_restore -U cubecrafter -d cubecrafter_restored --single-transaction /tmp/db.dump
docker exec cubecrafter-db psql -U cubecrafter -d cubecrafter_restored -f /tmp/counts.sql
```

If the backup of the damaged state fails its check, go on without it: the damaged database itself is kept. When the counts look right, swap, bring the schema up to date (an older dump may be a migration behind), and start the bot:

```sh
docker exec cubecrafter-db psql -U cubecrafter -d postgres -c "ALTER DATABASE cubecrafter RENAME TO cubecrafter_damaged"
docker exec cubecrafter-db psql -U cubecrafter -d postgres -c "ALTER DATABASE cubecrafter_restored RENAME TO cubecrafter"
docker run --rm --network cubecrafter --env-file /etc/cubecrafter/bot.env --entrypoint /usr/local/bin/migrate "$(docker inspect -f '{{.Config.Image}}' cubecrafter)" up
docker start cubecrafter
```

If `migrate` stops at `load config: stat /config/config.yaml`, the bot's image is older than the move to Secrets Manager (built on 2026-12-24) and reads only the file: use `-v /etc/cubecrafter:/config:ro` in place of `--env-file …`.

Drop `cubecrafter_damaged` only once you are sure (`dropdb -U cubecrafter cubecrafter_damaged` in the container), and delete the files in the container's `/tmp`.

Two effects of going back in time: a reminder already sent today can go out again, since `last_sent_date` went back too; and if today's challenge isn't in the dump, the bot generates a new one at start.

### D. The instance is lost

If the instance is broken but still listed in Lightsail, **don't delete it yet**: its automatic snapshots would go with it. A new instance from the newest snapshot is the quickest way back, since it holds the containers and `bot.env` too. Move the static IP to it: the key in `bot.env` works from no other address. Restore the newest dump over it as in C if the dump is newer.

Without a snapshot: create an instance with Docker, the network `cubecrafter`, and the `cubecrafter-db` container (`POSTGRES_USER` and `POSTGRES_DB` both `cubecrafter`, the password from the secret `cubecrafter/production`, the volume `cubecrafter-pgdata` on `/var/lib/postgresql`, no published port, `--restart unless-stopped`). Restore into its empty `cubecrafter` database as in A, write `/etc/cubecrafter/bot.env` with a new access key (`config.md`, steps 2 and 3; if the static IP changed, put the new one in the policy), update the `LIGHTSAIL_HOST` and `LIGHTSAIL_HOST_KEY` secrets, and deploy. Then set the backups up again. **Never while the old instance still runs the bot:** two bots on one token answer everything twice.
