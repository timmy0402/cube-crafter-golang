# Configuration (`app/platform/config`, `app/platform/secrets`)

The bot and `cmd/migrate` get their settings from `config.Load`. One environment variable picks the source:

| `CONFIG_SECRET_ID` | Source | Used in |
|---|---|---|
| Not set, or empty | `config.yaml` in the working directory | Development, CI |
| Set (a secret's name or ARN) | That secret in AWS Secrets Manager, read with `AWS_REGION`, `AWS_ACCESS_KEY_ID` and `AWS_SECRET_ACCESS_KEY` | Production |

The secret holds the same YAML text as `config.yaml`, so both go through the same struct and `parse`, which checks the `postgres` fields. For the secret, `Load` also checks what only the bot needs (`validateBotConfig`): a `discord.token`, IDs that are IDs, a `scrambler.base_url` that is an address, and no half-filled `s3` section. The deploy runs `migrate` before it stops the running bot, so a secret the new bot couldn't start from fails there. For the file it doesn't check these, so `cmd/migrate` runs locally with only `postgres:` filled in. `config.yaml.dist` is the template for both. `cmd/migratedata` always reads the file (`ReadConfig`): it is a one-time tool.

At start, one line names the source, never a value:

```
msg="config loaded" source=config.yaml
msg="config loaded" source="secrets manager" secret=<name>
```

This repo is public, so production's setup isn't described here. Setting it up, changing a value and going back to an older image are in the owner's private vault, `Build/Production Settings Runbook`.

## `scrambler.base_url`

Where scrambles come from (scrambler.md). Empty means the public `https://api.cubecrafter.app`, which is right for development but limits each client's requests. A bot that shares a Docker network with the API sets its container's address instead. `ScramblerConfig.URL()` accepts an `http://` or `https://` address of a host, with a port if needed, and nothing after it: the API's picture links start at the root, so a path would be dropped without a word. A forgotten setting doesn't stop the bot, so it logs the address it uses at start:

```
msg="scrambles come from" url=https://api.cubecrafter.app
```

## Rules worth keeping

- **No fallback.** A secret that can't be read stops the start, even with a good `config.yaml` beside it. A file left behind could start the bot with old settings, or as another bot.
- **Read once, at start.** A running bot doesn't notice an AWS outage, and doesn't notice a changed secret either: restart it.
- **No retry in the code.** A failed read exits, as a failed database ping does, and the container's restart policy is the retry. The call has 10 s (`secretTimeout`).
- **No AWS SDK.** It is one signed POST. `app/platform/sigv4` does the signing for this and for `app/storage`.
- **No error holds a value.** AWS's errors carry its code only (`secrets: GetSecretValue <name>: 400 AccessDeniedException`), never the key, the signature or the secret. A YAML error names only the line (`hideText`), since the library quotes the text it stopped at. An ID error names only the field: a token could be pasted there. This holds for `config.yaml` too.

## When it fails

| `load config: …` | Cause |
|---|---|
| `open …/config.yaml: no such file or directory` | No file in the working directory. Where a secret is expected: `CONFIG_SECRET_ID` isn't set |
| `config: AWS_REGION is required when CONFIG_SECRET_ID is set` | That variable is missing or empty |
| `400 AccessDeniedException` | The key isn't allowed to read that secret, or the secret's name is mistyped |
| `400 ResourceNotFoundException` | No such secret in `AWS_REGION` |
| `400 UnrecognizedClientException` | AWS doesn't know the access key ID |
| `400 InvalidSignatureException` | The secret access key is wrong, or the machine's clock is off by minutes |
| `config: not usable YAML, line 12` | A mistake at that line or just above it. Often a value that needs double quotes, or a value on its section's line |
| `config: … is required`, or `… is not a Discord ID` | The YAML is fine, but that setting is missing or wrong. If it is there, its indentation is lost: YAML then reads `discord:` as an empty section, without an error |
| `config: scrambler.base_url is not an address like …` | No `http://` in front, or a path, a query or a login in it |
| `… context deadline exceeded` | No answer from AWS in 10 s |

## Tests

```sh
go test ./app/platform/... ./app/storage/
```

| File | Checks |
|---|---|
| `config/config_test.go` | The source for each case; no fallback for an unreadable, empty, broken or incomplete secret; the missing variable named; no value in the log line or in an error; the bot's settings checked in the secret and not in the file. Also `AppID`, `DevGuild`, both `ConnString`s, `ScramblerConfig.URL`, `S3Config.Enabled` |
| `secrets/client_test.go` | The request as AWS's reference shows it, with the host, date and operation signed; the region's URL; AWS's error codes; a binary or cut-off secret refused without being shown |
| `sigv4/sigv4_test.go` | The signature against AWS's own `get-vanilla` example |

Checked by hand on 2026-12-24: a request to the real AWS endpoint with a made-up key (`UnrecognizedClientException`), and `deploy.sh` with the real image against a fake Secrets Manager that recomputed each signature with `botocore`.
