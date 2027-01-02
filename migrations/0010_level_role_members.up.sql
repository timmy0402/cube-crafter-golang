-- What the bot last did about a user's level role in a server with level roles
-- on (level_roles), so that it only asks Discord again when something changed.
-- role_id is the role it gave them, or NULL if they weren't in the server at
-- checked_at. unfinished is set before the bot changes their roles and cleared
-- once it has stored the outcome: while it is set, they may have other level
-- roles than role_id. Turning level roles off in a server deletes its rows. Only
-- level roles use this: it isn't a list of a server's members.
CREATE TABLE level_role_members (
    user_id    bigint      NOT NULL REFERENCES users (user_id),
    guild_id   bigint      NOT NULL,
    role_id    bigint,
    checked_at timestamptz NOT NULL,
    unfinished boolean     NOT NULL DEFAULT false,
    PRIMARY KEY (user_id, guild_id)
);
