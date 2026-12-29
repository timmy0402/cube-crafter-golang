-- The roles the bot created in a server that turned level roles on: one per
-- 3x3 level, the level in whole seconds (20 is sub-20). A server with no rows
-- has them off.
CREATE TABLE level_roles (
    guild_id bigint   NOT NULL,
    level    smallint NOT NULL CHECK (level > 0),
    role_id  bigint   NOT NULL UNIQUE,
    PRIMARY KEY (guild_id, level)
);
