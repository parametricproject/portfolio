CREATE TABLE profile_changes (
    id TEXT PRIMARY KEY NOT NULL,
    operation TEXT NOT NULL CHECK (operation IN ('create','delete','deleted')),
    name TEXT NOT NULL DEFAULT '',
    changed_at TEXT NOT NULL
) STRICT;
