CREATE TABLE profile (
    singleton INTEGER PRIMARY KEY CHECK (singleton=1),
    id TEXT NOT NULL UNIQUE,
    name TEXT NOT NULL,
    revision INTEGER NOT NULL CHECK (revision>=1),
    created_at TEXT NOT NULL,
    modified_at TEXT NOT NULL
) STRICT;
