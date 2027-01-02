# Level roles (`/level_roles`)

An admin runs `/level_roles on`, and the bot creates one Discord role per 3x3 level (Sub-60 to Sub-5; `domain.md`, `level`). From then on a member's role follows their level, in every server that has level roles on and that they are in, and replaces the role of their old level. Added on 2026-12-28; the Python bot never had it.

The owner's choices:
- The bot creates the roles, with no color and **no permissions**: members time themselves, so anyone can reach sub-5 by clicking fast.
- A new level changes the role in every such server, also after a solve in a DM.
- The role follows the level down too, after `/delete_time` or `/adjust_time`.
- A member who already has a level gets the role at their next saved 3x3 solve, or with `/personal_bests` for the 3x3. Nobody gets one just because an admin turned it on.
- `off` deletes the roles.
- The bot's default install permissions don't ask for Manage Roles. An admin turns it on for the bot's role, and `/level_roles on` says so when it is missing.

## Files

| File | Contents |
|---|---|
| `app/usecase/enable_level_roles.go`, `disable_level_roles.go` | `/level_roles on` and `off`. |
| `app/usecase/sync_level_roles.go` | `SyncLevelRoles`, the check: `Execute`, `Stop`, `Resume`; its limits. |
| `app/endpoints/command/level_roles.go`, `embed/level_roles.go` | The command, and every text of it. |
| `app/endpoints/levelrole/` | `Manager`, the `usecase.LevelRoleManager` for Discord: names the roles, and works out from the bot's own roles what it may do. `Check`, which runs the use case after a reply and logs what it did. |
| `app/adapter/postgres/level_role.go`, `level_role_member.go` | The queries (`postgres.md`). |
| `migrations/0009_level_roles`, `0010_level_role_members` | The two tables. |

## The two tables

- **`level_roles`**: the role ID for each level of a server. A server is on when it has rows. The ID is what counts, so an admin can rename, color and move the roles.
- **`level_role_members`**: the level role the bot last gave a user in a server that is on, or a `NULL` role for "wasn't a member at `checked_at`". Only the check uses it. It isn't a membership table: `/leaderboard` still asks Discord (`router.md`, "Server members"). `off` deletes the server's rows, and `UpsertLevelRoleMember` stores nothing for a server that is off. **`unfinished`** is set before the check changes someone's roles and cleared with the outcome. While it is set, `role_id` can't be trusted, so the next check looks whatever the level is. Without it, a swap that failed halfway looked finished once the level went back, and the member kept two level roles.

## `/level_roles`

Both subcommands defer privately and refuse in a DM. `default_member_permissions` is Manage Roles, so Discord only offers the command to members who could create the roles themselves; a server's admins can change that in Server Settings > Integrations.

- **`on`** reads the server's roles and the bot's own (`GuildRoles`). Without Manage Roles or Administrator it creates nothing, so no refused call is made. Otherwise it creates each missing role, fastest first, and stores its ID before the next, so running it again finishes a run that was cut short. The reply names the roles that aren't below the bot's highest, which Discord doesn't let it give. Running it again is also the repair: it creates the roles an admin deleted.
- **`off`** deletes each role and forgets it. A role the bot may not delete is forgotten too, and named in the reply: level roles are off either way.
- One lock covers both, so two admins can't create two sets. It is in memory: there is one replica.

## The check

`levelrole.Check.AfterReply` asks the router to run it after the reply (`endpoints.AfterReply`), for a 3x3 Confirm, `/delete_time`, `/adjust_time` and 3x3 `/personal_bests`. So it is outside the transaction, and the reply neither waits for it nor shows its failures.

1. One query (`GetLevelRoleState`) reads the best 3x3 Ao12 and every server that is on, with its roles and what is stored for this user.
2. The servers where the stored role isn't the one the user should have are the only ones contacted. Usually there are none, and no call is made.
3. The server the user is in goes first and needs no lookup, since the interaction carries the member's roles. Comparing those also repairs a role taken away by hand there.
4. Elsewhere `GET /guilds/{guild}/members/{user}` gives the roles. If something has to change, the row is marked `unfinished` first. Then the right role is added, and the other level roles removed, in that order: a failure in between leaves two, not none.
5. The outcome is written last, which ends `unfinished`. A server that failed, or wasn't reached, still differs or is still marked, and the next check takes it up.

| Case | What happens |
|---|---|
| Not a member | Stored, and asked again after 24 hours, or as soon as they use the bot there. |
| An admin deleted the role | It is forgotten, and the member gets the closest slower one (`level.BestOf`): with Sub-7 gone, Sub-8. |
| One server fails | Logged, and the others go on. |
| Hasn't accepted the server's rules (`pending`) | Nothing is changed or stored, and each check asks again (one lookup) until they have. Users report that a role lets a member in without accepting the rules. |
| A role that isn't below the bot's highest | Logged, and **only that role** is left alone for an hour, for everyone, or until `/level_roles on` (`Resume`): the owner's choice. Members at other levels aren't affected. Someone who should get it keeps their old role meanwhile. Someone who should lose it gets their new role at once, and has both until the bot may take the old one. |
| Any other 403, or an unknown server | Logged, and the **whole server** is left alone for an hour, for everyone, or until `/level_roles on`. In memory, as for a role, so a restart ends it too. |
| A 429 that `Client.Do` gives back | The check ends. |
| Time | 10 s for a server, a minute for the whole check. |
| Shutdown | `Stop`, at the signal: the server in progress is finished and no other started, so at most 10 s of the 20 s grace. |

**Why a refusal costs two more calls.** Discord's docs give one code for a missing permission (`50013`) and don't say whether a role that is too high has another. So `refused` doesn't rely on it: it reads the server's roles and the bot's own (`GuildRoles`, as `on` does), and blames the role only if the bot may manage roles and that role isn't below its own.

**One check at a time** for the whole bot, so checks stay far below Discord's 50 requests a second; one with nothing to do doesn't wait. A second solve during a user's check makes that check run once more at the end.

**Calls to Discord**, for a user in 3 of 150 servers that are on, using the bot in one of them: 0 when nothing changed, 152 for the first check ever, 8 for a new level, and 147 once a day to see whether they joined another.

**What it misses:** someone who joins a server without using the bot there gets the role at their first check elsewhere once the stored "not a member" is 24 hours old. Someone who leaves and comes back, or whose role is taken by hand, gets it back when they use the bot there or reach a new level.

## Discord's rules

Checked on 2026-12-28, under <https://docs.discord.com/developers/>:

- `resources/guild`: the calls. All but the lookups need Manage Roles. **A role created without `permissions` gets those of @everyone**, so the bot always sends `"0"`. Get Guild Member asks for no intent, unlike the member list.
- `resources/guild`, checked on 2027-01-02: `pending` is "whether the user has not yet passed the guild's Membership Screening requirements". It isn't sent in events that only non-pending users can trigger, so a click needs no such check. The docs **don't** say that a role skips the screening. Users on Discord's forum do.
- `topics/permissions`: a bot can only grant roles below its own highest. Roles with the same position "are sorted by id"; `above` takes the older one as the higher.
- `topics/rate-limits`: no numbers for these calls, and limits shouldn't be hard-coded. 10,000 answers of 401, 403 or 429 in 10 minutes block the bot's IP, which is why a server that refuses is left alone.
- `interactions/application-commands`: `default_member_permissions`.
- `topics/opcodes-and-status-codes`: `10004` unknown server, `10007` unknown member, `10011` unknown role, `30005` 250 roles, `50001` and `50013` for missing access and permissions. Any 403 counts as `ErrMissingPermission`.
- `topics/oauth2`: in a server that requires 2FA for moderation, Manage Roles only works if the **bot owner's account** has 2FA.

## Logs

- `level roles: checked` (Info), when calls were made: `updated`, `waiting` (not for now: `pending`, or an old role left alone), `failed`, `left`, `calls`, `took`.
- `level roles: server failed, the next check tries it again` (Warn), with the server and Discord's answer. For a role that is too high it starts `role … isn't below the bot's highest`.
- `level roles: check stopped early, the next one does the rest` (Warn), or `… stopped for shutdown` (Info), with how many servers are left.
- `level roles: check failed` (Warn): the first query failed.

## Testing

| File | Covers |
|---|---|
| `usecase/enable_level_roles_test.go`, `disable_level_roles_test.go` | Every role created, only the missing ones, no permission (nothing asked for), a run cut short and finished, a role that couldn't be stored deleted again, roles too high; off with roles gone, too high or not allowed, the members' rows deleted, another server untouched. |
| `usecase/sync_level_roles_test.go` | A server the bot is used in, in 11 cases; the calls for 150 servers, from the first check to days later; joined since; a role created again; one server failing; a change that fails halfway while the level goes back; a server's refusal and its hour, for five reasons; a role that is too high to give, or to take; a pending member; a rate limit; both time limits, `Stop`, a second solve during a check, and turns, in fake time; a member leaving midway; the order of the servers. |
| `endpoints/levelrole/levelrole_test.go` | What the bot may do, from its roles and their positions; the log lines, and that the check comes after the reply. |
| `command/level_roles_test.go`, `component/timer_test.go` | The replies, all private; the DM refusal; who is offered the command; which handlers run the check, with what, in a server and in a DM. |
| `discord/service_test.go`, `command_test.go`, `postgres/level_role*_test.go` | The calls and the error codes; `pending`; the queries, `unfinished` included, with 150 servers for the one that runs after every solve. |

## Live check

**Not run yet.** It needs the migrations applied, the test bot, and level roles on in two test servers. The test bot's commands only appear in its `dev_guild_id`, so point that at the second server for one start. A third server without the test account is better still.

1. A member without Manage Roles doesn't see `/level_roles`.
2. `on` without the permission says what to turn on. With it: 13 roles, no permissions. Note their order, and whether the reply calls any of them too high.
3. 3x3 `/personal_bests` gives the role in both servers. A new level swaps it in both, `/delete_time` drops it back, and the next solve logs no `level roles` line. Note `calls` and `took`.
4. The server the account isn't in: no warning. A warning means that Discord answers a non-member with another code than `10007`.
5. Delete the member's role in Server Settings, then save a solve there: the next slower role arrives.
6. In one server, drag a level role above the bot's and reach that level: the reply is normal, one warning names the role and shows Discord's code, and the other server gets its role. A second account at another level still gets its role there, within the hour. `on` names the problem. Fix it, run `on` again, and the next solve catches up.
7. Turn on rules screening in the second server, and join it with an account that has a level, without accepting the rules. Save a solve in the first server: no role in the second, and the log says `waiting=1`. Accept the rules and solve again: the role arrives.
8. `off`: the roles are gone, and the server has no rows in either table.

Not in Discord's docs, so this settles it: where a new role lands in the list, the code for a role that is too high, the one for a user who isn't a member, and whether opening the invite link again changes the bot's permissions.
