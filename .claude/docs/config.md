# Configuration (`app/platform/config`, `app/platform/secrets`)

The bot and `cmd/migrate` get their settings from `config.Load`. One environment variable picks the source:

| `CONFIG_SECRET_ID` | Source | Used in |
|---|---|---|
| Not set, or empty | `config.yaml` in the working directory | Development, CI |
| Set (a secret's name or ARN) | That secret in AWS Secrets Manager, read with `AWS_REGION`, `AWS_ACCESS_KEY_ID` and `AWS_SECRET_ACCESS_KEY` | Production |

The secret holds the same YAML text as `config.yaml`, so both go through the same struct and `parse`, which checks the `postgres` fields. For the secret, `Load` also checks what only the bot needs (`validateBotConfig`): a `discord.token`, IDs that are IDs, and no half-filled `s3` section. For the file it doesn't, so `cmd/migrate` runs locally with only `postgres:` filled in. `config.yaml.dist` is the template for both. `cmd/migratedata` always reads the file (`ReadConfig`): it is a one-time tool.

At start, one line names the source, never a value:

```
msg="config loaded" source=config.yaml
msg="config loaded" source="secrets manager" secret=cubecrafter/production
```

## Rules worth keeping

- **No fallback.** A secret that can't be read stops the start, even with a good `config.yaml` beside it. A file left behind could start the bot with old settings, or as another bot.
- **Read once, at start.** A running bot doesn't notice an AWS outage, and doesn't notice a changed secret either: restart it. A bot that restarts during an outage can't start; Docker keeps retrying (`--restart unless-stopped`).
- **No retry in the code.** A failed read exits, as a failed database ping does, and Docker's restart is the retry. The call has 10 s (`secretTimeout`).
- **No AWS SDK.** It is one signed POST. `app/platform/sigv4` does the signing for this and for `app/storage`.
- **Errors carry AWS's code only** (`secrets: GetSecretValue cubecrafter/production: 400 AccessDeniedException`), never the key, the signature or the secret. The deploy prints them in GitHub's log. For the same reason a YAML error names only the line (`hideText`), since the library quotes the text it stopped at, and an ID error names only the field: a token could be pasted there. This holds for `config.yaml` too.

## What stays on the instance

Lightsail has no documented way to give an instance an IAM role, as EC2 has, so something on the machine must hold a credential. It is one IAM key, in `/etc/cubecrafter/bot.env`, that can read one secret, and only from the instance's static IP. Taken off the machine it is useless. Whoever has root on the machine can still read the secret through it.

`deploy.sh` passes the file with `docker run --env-file`, for `migrate` and for the bot. Docker stores the variables with the container, so `docker restart` and a reboot need no file, and a changed `bot.env` takes effect only when the container is created again: at the next deploy.

## Setup

Do steps 1 to 4 before approving the first deploy that needs them. None of them touches the running bot.

### 1. The secret

Secrets Manager console, in the instance's region → Store a new secret → **Other type of secret** → **Plaintext**. Clear the box and paste the whole production config. Encryption key: `aws/secretsmanager` (the default; another key would also need `kms:Decrypt`). Name: `cubecrafter/production`. No rotation. It costs about $0.40 a month.

On the instance, `sudo cat /etc/cubecrafter/config.yaml` shows the current one.

### 2. The IAM user

IAM → Users → Create user (`cubecrafter-bot`, no console access), with this inline policy, then an access key for it:

```json
{
  "Version": "2012-10-17",
  "Statement": [
    {
      "Effect": "Allow",
      "Action": "secretsmanager:GetSecretValue",
      "Resource": "arn:aws:secretsmanager:<region>:<account id>:secret:cubecrafter/production-??????",
      "Condition": { "IpAddress": { "aws:SourceIp": "<static IP>/32" } }
    }
  ]
}
```

Keep the six question marks: AWS adds six random characters to a secret's ARN.

### 3. `bot.env` on the instance

```sh
sudo install -g docker -m 0640 /dev/null /etc/cubecrafter/bot.env   # first time only: it empties the file
sudo nano /etc/cubecrafter/bot.env
```

With no quotes and no spaces around `=`:

```sh
CONFIG_SECRET_ID=cubecrafter/production
AWS_REGION=<region>
AWS_ACCESS_KEY_ID=<key id>
AWS_SECRET_ACCESS_KEY=<secret>
```

The group is `docker` because `docker run` reads the file as the user who runs it, which is the deploy's SSH user.

### 4. Check it

On the instance, before deploying. It reads the secret as the bot will, from the bot's network, and compares it with the file without printing either:

```sh
docker run --rm --network cubecrafter --env-file /etc/cubecrafter/bot.env \
  public.ecr.aws/aws-cli/aws-cli:2.44.6 secretsmanager get-secret-value \
  --secret-id cubecrafter/production --query SecretString --output text |
  sudo diff -qB --strip-trailing-cr - /etc/cubecrafter/config.yaml && echo same
```

It must print `same`. `Files - and … differ` with no error above it means the pasted text changed on the way: a web terminal can add or drop spaces, and YAML depends on them. With an error above it, see the table below.

### 5. Deploy

Push and approve. `migrate` reads the secret first, while the old bot still runs, so a key that doesn't work, or a secret the bot couldn't start from, fails the deploy and leaves the old bot answering. A value that looks right but isn't, such as an old Discord token, gets past it: only the new bot finds out, after the old one has stopped. Then check:

```sh
docker logs cubecrafter 2>&1 | grep 'config loaded'     # source="secrets manager"
docker inspect -f '{{.Mounts}}' cubecrafter             # []
```

### 6. Delete the files

After a few good days, not before: images older than this change read only the file, so a rollback to one of them needs it ("Going back to an older image", below).

```sh
sudo rm /etc/cubecrafter/config.yaml /root/cubecrafter-config/prod.yaml
```

`prod.yaml` is the copy the cutover was prepared with. Both also stay in Lightsail's automatic snapshots for 7 more days, and in a manual snapshot until it is deleted (one was taken on 2026-12-21). Changing the tokens makes those copies worthless.

## Changing a value

1. Change it where it is used, if it has to match: `ALTER ROLE` for the database password, the Discord or Top.gg site for a token.
2. Secrets Manager → the secret → Retrieve secret value → Edit → Plaintext.
3. `docker restart cubecrafter` on the instance. It is offline for a few seconds, and open timers are lost.

A YAML mistake here stops the bot at that restart. The earlier version stays readable in the console, under Versions, as `AWSPREVIOUS`.

To replace the IAM key: create a second one, put it in `bot.env`, check that it can read the secret, deploy, then delete the first. The check is step 4's `docker run` with `>/dev/null && echo ok` in place of the comparison, which needs the old file.

## Going back to an older image

Use the deploy script **of the commit you go back to**, since it gives the image its settings the way that image reads them. Today's script passes only `bot.env`, so an image from before Secrets Manager stops at `load config: stat /config/config.yaml`. The instance keeps the newest 5 images; `docker image ls cubecrafter` there lists their tags, which are full commit hashes. From the repo on the PC, in **Git Bash** (PowerShell can change the script's line endings on the way):

```sh
sha=<full commit hash>
git show "$sha:deploy/lightsail/deploy.sh" | ssh <user>@<static IP> bash -s -- "$sha"
```

It is a normal deploy: it migrates, stops the running bot, starts the old image and waits for it to connect. Going back to an image from before Secrets Manager (`421f40f` and older) also needs `/etc/cubecrafter/config.yaml` still on the instance. The next approved push to `main` deploys the newest code again, so fix or revert the problem before approving one.

## When it fails

| `load config: …` | Cause |
|---|---|
| `open /config/config.yaml: no such file or directory`, in production | `CONFIG_SECRET_ID` is missing from `bot.env` |
| `config: AWS_REGION is required when CONFIG_SECRET_ID is set` | That line is missing or empty in `bot.env` |
| `400 AccessDeniedException` | The policy doesn't allow it: the wrong IP, or a region, account or name in its `Resource` that isn't the secret's. A mistyped `CONFIG_SECRET_ID` gives this too, since the policy allows only the one name |
| `400 ResourceNotFoundException` | No such secret in `AWS_REGION` |
| `400 UnrecognizedClientException` | AWS doesn't know the access key ID: mistyped, deleted or inactive |
| `400 InvalidSignatureException` | The secret access key is wrong, or the machine's clock is off by minutes |
| `secret cubecrafter/production: config: not usable YAML, line 12` | A mistake at that line or just above it. The text itself is left out on purpose. Often a value that needs double quotes, or a value on its section's line |
| `secret cubecrafter/production: config: … is required`, or `… is not a Discord ID` | The YAML is fine, but that setting is missing or wrong. If it is there, its indentation is lost: YAML then reads `discord:` as an empty section, without an error |
| `… context deadline exceeded` | No answer from AWS in 10 s |

## Tests

```sh
go test ./app/platform/... ./app/storage/
```

| File | Checks |
|---|---|
| `config/config_test.go` | The source for each case; no fallback for an unreadable, empty, broken or incomplete secret; the missing variable named; nothing secret in the log line or in an error; the bot's settings checked in the secret and not in the file. Also `AppID`, `DevGuild`, both `ConnString`s, `S3Config.Enabled` |
| `secrets/client_test.go` | The request as AWS's reference shows it, with the host, date and operation signed; the region's URL; AWS's error codes; a binary or cut-off secret refused without being shown |
| `sigv4/sigv4_test.go` | The signature against AWS's own `get-vanilla` example |

Checked by hand on 2026-12-24: a request to the real AWS endpoint with a made-up key (`UnrecognizedClientException`), and `deploy.sh` with the real image against a fake Secrets Manager that recomputed each signature with `botocore`. Every wrong setting failed at `migrate` with the old container still running.
