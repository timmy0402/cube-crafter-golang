#!/usr/bin/env bash
# Backs up the production database: dumps it with pg_dump, checks the dump can
# be read back, and uploads it to S3. cubecrafter-backup.timer runs it once a
# day on the Lightsail instance, as root. .github/workflows/backup.yml installs
# it there. Setup and restoring: .claude/docs/backup.md.
#
# Its settings come from the environment (cubecrafter-backup.service reads them
# from /etc/cubecrafter-backup/backup.env):
#
#   BACKUP_BUCKET          the S3 bucket
#   HEALTHCHECK_URL        the check's ping URL, https://hc-ping.com/<uuid>
#   AWS_ACCESS_KEY_ID      a key that may only s3:PutObject under db/
#   AWS_SECRET_ACCESS_KEY
#   AWS_DEFAULT_REGION     the bucket's region
set -euo pipefail
# The dump holds users' Discord IDs and names: only root may read it.
umask 077

readonly DB_CONTAINER=cubecrafter-db
readonly DB_USER=cubecrafter
readonly DB_NAME=cubecrafter
# Pinned: AWS pushes a version's tag only once.
readonly AWS_IMAGE=public.ecr.aws/aws-cli/aws-cli:2.44.6
# The bot, its database and the API share this machine's memory.
readonly AWS_MEMORY=256m
# Tables that are never empty in production: a dump with no rows in one of them
# is refused.
readonly REQUIRED_TABLES=(users solve_times)

# ping tells Healthchecks.io about this run: "start", or its exit status, where
# 0 is a success and anything else raises an alert. A failed ping is only
# logged: it must not fail a good backup, and Healthchecks.io raises an alert by
# itself when no success arrives.
ping() {
	curl -fsS -m 10 --retry 3 -o /dev/null "${HEALTHCHECK_URL%/}/$1" ||
		echo "warning: the \"$1\" ping didn't reach Healthchecks.io" >&2
}

# count_rows prints how many rows the dump file $1 holds for the table $2, 0 if
# the table isn't in it. pg_restore writes a table's data as one COPY block, a
# line per row (a line break inside a value is escaped), that ends with "\.".
count_rows() {
	docker exec -i "$DB_CONTAINER" \
		pg_restore --data-only --schema=public --table="$2" -f - <"$1" |
		awk '/^COPY / { counting = 1; next } /^\\\.$/ { counting = 0 } counting { rows++ } END { print rows + 0 }'
}

dir=
# finish runs however the script ends, so every failure is reported and no dump
# stays on the disk.
finish() {
	local status=$?
	trap - EXIT
	if [[ -n "$dir" ]]; then
		rm -rf -- "$dir"
	fi
	if [[ -n "${HEALTHCHECK_URL:-}" ]]; then
		ping "$status"
	fi
	exit "$status"
}
trap finish EXIT
# Without these, a run stopped partway would report the status of its last
# finished command, which is usually 0, as a success.
trap 'exit 130' INT
trap 'exit 143' TERM

for name in HEALTHCHECK_URL BACKUP_BUCKET AWS_ACCESS_KEY_ID AWS_SECRET_ACCESS_KEY AWS_DEFAULT_REGION; do
	if [[ -z "${!name:-}" ]]; then
		echo "$name is empty: set it in /etc/cubecrafter-backup/backup.env" >&2
		exit 1
	fi
done
ping start

dir=$(mktemp -d)
file="cubecrafter-$(date -u +%Y-%m-%dT%H%M%SZ).dump"

# 1. Dump. pg_dump reads one consistent snapshot and blocks no reader or writer,
# so the bot keeps running. The container's own pg_dump always matches the
# server's version. The lock timeout stops it waiting forever behind a
# migration.
echo "== dumping $DB_NAME"
docker exec "$DB_CONTAINER" \
	pg_dump -U "$DB_USER" -d "$DB_NAME" --format=custom --lock-wait-timeout=60s >"$dir/$file"

# 2. Read the whole dump back, without a database: pg_restore turns it into SQL,
# which is thrown away, and fails on a file that is cut short or damaged. Then
# count the rows of the tables that matter: a dump of an emptied table reads
# back without an error.
echo "== checking the dump"
docker exec -i "$DB_CONTAINER" pg_restore -f /dev/null <"$dir/$file"
for table in "${REQUIRED_TABLES[@]}"; do
	rows=$(count_rows "$dir/$file" "$table")
	echo "$table: $rows rows"
	if ((rows == 0)); then
		echo "the dump holds no rows of the table $table" >&2
		exit 1
	fi
done

# 3. Upload. The keys are passed by name, so their values don't show in the
# process list.
echo "== uploading $file ($(stat -c %s "$dir/$file") bytes)"
docker run --rm --memory "$AWS_MEMORY" \
	-e AWS_ACCESS_KEY_ID -e AWS_SECRET_ACCESS_KEY -e AWS_DEFAULT_REGION \
	-v "$dir:/backup:ro" \
	"$AWS_IMAGE" s3 cp --only-show-errors "/backup/$file" "s3://$BACKUP_BUCKET/db/$file"

echo "== done: s3://$BACKUP_BUCKET/db/$file"
