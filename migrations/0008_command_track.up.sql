CREATE TABLE command_track (
    command_name text    NOT NULL,
    usage_month  text    NOT NULL CHECK (usage_month ~ '^[0-9]{4}-(0[1-9]|1[0-2])$'),
    usage_count  integer NOT NULL DEFAULT 0 CHECK (usage_count >= 0),
    PRIMARY KEY (command_name, usage_month)
);
