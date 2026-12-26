#!/usr/bin/env bash
# Deploys one image of the bot on the Lightsail instance. CI runs it over SSH,
# after `docker load` has put cubecrafter:<tag> on the instance:
#
#   ssh <instance> bash -s -- <tag> < deploy/lightsail/deploy.sh
#
# The bot and migrate read their settings from AWS Secrets Manager. The
# instance holds only ENV_FILE: which secret to read, and a key that can read
# nothing else (.claude/docs/config.md). The script migrates the database,
# stops the running bot, starts the new image, waits for it to connect to
# Discord, and keeps the newest KEEP_IMAGES images for a rollback by hand.
# Exactly one bot container runs at a time: two would open two gateway sessions
# and answer every interaction twice.
#
# CI's log is public, and the bot's log lines name users and servers. So this
# script never prints them: it says where to read them on the instance.
set -euo pipefail

readonly IMAGE=cubecrafter
readonly CONTAINER=cubecrafter
# CONFIG_SECRET_ID, AWS_REGION, AWS_ACCESS_KEY_ID and AWS_SECRET_ACCESS_KEY.
# Docker keeps them with the container, so a restart needs no file.
readonly ENV_FILE=/etc/cubecrafter/bot.env
# The Docker network the bot shares with its PostgreSQL container, which the
# settings name as postgres.host. The database publishes no port, so only
# containers on this network reach it.
readonly NETWORK=cubecrafter
# The network of the Cube Crafter API, which the bot gets its scrambles from
# (scrambler.base_url in the settings). The bot joins both networks, so that the
# API, which is open to the internet, never shares one with the database.
readonly API_NETWORK=cubecrafter-api
# The bot needs up to 30 s to stop: 20 s for commands still running
# (shutdownGrace in cmd/main.go), then up to 10 s to close the gateway. Docker's
# default of 10 s would kill it in the middle of that.
readonly STOP_TIMEOUT=35
# How long the new bot gets to log READY_LINE.
readonly READY_TIMEOUT=90
readonly READY_LINE='gateway: all shards ready'
readonly KEEP_IMAGES=5
# Where the stopped bot's last log lines go, since its container is removed.
# Each deploy overwrites it.
readonly PREVIOUS_LOG=$HOME/cubecrafter-previous.log
readonly PREVIOUS_LOG_LINES=1000

tag=${1:?usage: deploy.sh <image tag>}
image="$IMAGE:$tag"

if ! docker image inspect "$image" >/dev/null 2>&1; then
	echo "image $image isn't on this instance: docker load it first" >&2
	exit 1
fi
# docker run reads the file as the user running this script, not as root.
if [[ ! -r "$ENV_FILE" ]]; then
	echo "$ENV_FILE is missing, or $(id -un) can't read it (it should be root:docker, 0640)" >&2
	exit 1
fi
if ! docker network inspect "$NETWORK" >/dev/null 2>&1; then
	echo "Docker network $NETWORK is missing: create it, and the database container on it, first" >&2
	exit 1
fi

# The API's own deploy does the same, so either can be deployed first.
docker network inspect "$API_NETWORK" >/dev/null 2>&1 || docker network create "$API_NETWORK" >/dev/null

# 1. Migrate with the new image while the old bot still runs, so a failed
# migration leaves the old bot answering. So does a secret that can't be read or
# lacks a setting the bot needs, since migrate reads the one the bot is about to.
echo "== migrate up ($image)"
docker run --rm --name "$CONTAINER-migrate" \
	--network "$NETWORK" \
	--env-file "$ENV_FILE" \
	--entrypoint /usr/local/bin/migrate \
	"$image" up

# 2. Stop the running bot, with its full shutdown time. Its exit code shows
# whether it stopped cleanly (0) or was killed (137). Failing to save its log
# doesn't stop the deploy: no bot is running at this point.
if docker container inspect "$CONTAINER" >/dev/null 2>&1; then
	echo "== stopping the running bot"
	docker stop -t "$STOP_TIMEOUT" "$CONTAINER" >/dev/null
	code=$(docker container inspect --format '{{.State.ExitCode}}' "$CONTAINER")
	echo "exit code: $code"
	if [[ "$code" == 137 ]]; then
		echo "warning: the bot was killed, not stopped: it didn't exit within ${STOP_TIMEOUT}s" >&2
	fi
	if (umask 077 && docker logs --tail "$PREVIOUS_LOG_LINES" "$CONTAINER" >"$PREVIOUS_LOG" 2>&1); then
		echo "its last log lines are in $PREVIOUS_LOG on the instance"
	else
		echo "warning: its last log lines couldn't be saved to $PREVIOUS_LOG" >&2
	fi
	docker rm "$CONTAINER" >/dev/null
fi

# 3. Start the new image. The restart policy brings it back after a crash or a
# reboot; the log options cap the logs at 250 MB. The container is created
# first and started once it is on both networks, since the bot may ask for the
# daily scramble as soon as it runs.
echo "== starting $image"
docker create --name "$CONTAINER" \
	--network "$NETWORK" \
	--restart unless-stopped \
	--stop-timeout "$STOP_TIMEOUT" \
	--log-driver json-file --log-opt max-size=50m --log-opt max-file=5 \
	--env-file "$ENV_FILE" \
	"$image" >/dev/null
docker network connect "$API_NETWORK" "$CONTAINER"
docker start "$CONTAINER" >/dev/null

# 4. Wait until it has connected to Discord. A restart means it exited (a bad
# config, say), so there is no point waiting longer. The logs are read into a
# variable first: piped into grep -q, docker logs could die of SIGPIPE and,
# with pipefail, turn a match into a failure.
deadline=$((SECONDS + READY_TIMEOUT))
while true; do
	logs=$(docker logs "$CONTAINER" 2>&1)
	if grep -qF "$READY_LINE" <<<"$logs"; then
		break
	fi
	restarts=$(docker container inspect --format '{{.RestartCount}}' "$CONTAINER")
	if ((restarts > 0)) || ((SECONDS >= deadline)); then
		echo "the bot didn't log \"$READY_LINE\" (restarts: $restarts). On the instance, see: docker logs --tail 100 $CONTAINER" >&2
		exit 1
	fi
	sleep 2
done
echo "== $image is running"
docker ps --filter "name=^${CONTAINER}\$" --format '{{.Names}} {{.Image}} {{.Status}}'

# 5. Keep the newest KEEP_IMAGES images. An image a container still uses can't
# be removed, so failures are ignored.
docker image ls "$IMAGE" --format '{{.CreatedAt}}	{{.Repository}}:{{.Tag}}' |
	sort -r | cut -f2 | tail -n +"$((KEEP_IMAGES + 1))" |
	while read -r old; do
		if [[ "$old" != "$image" ]]; then
			docker image rm "$old" >/dev/null 2>&1 || true
		fi
	done
