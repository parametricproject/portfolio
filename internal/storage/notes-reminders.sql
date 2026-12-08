ALTER TABLE directory_entries RENAME TO old_entries;
ALTER TABLE directory_versions RENAME TO old_versions;
DROP INDEX directory_children;

CREATE TABLE directory_versions (
    profile_id TEXT NOT NULL REFERENCES profile(id),
    tree TEXT NOT NULL CHECK(tree IN ('skills','interests','notes')),
    revision INTEGER NOT NULL CHECK(revision >= 0),
    PRIMARY KEY(profile_id,tree)
) STRICT;

CREATE TABLE directory_entries (
    id TEXT PRIMARY KEY NOT NULL,
    profile_id TEXT NOT NULL,
    tree TEXT NOT NULL,
    parent TEXT,
    kind TEXT NOT NULL CHECK(kind IN ('directory','text','url')),
    label TEXT NOT NULL,
    body TEXT NOT NULL,
    position INTEGER NOT NULL,
    created_at TEXT NOT NULL,
    modified_at TEXT NOT NULL,
    revision INTEGER NOT NULL,
    deleted INTEGER NOT NULL DEFAULT 0 CHECK(deleted IN (0,1)),
    UNIQUE(id,profile_id,tree),
    FOREIGN KEY(profile_id,tree) REFERENCES directory_versions(profile_id,tree),
    FOREIGN KEY(parent,profile_id,tree) REFERENCES directory_entries(id,profile_id,tree)
) STRICT;
CREATE INDEX directory_children ON directory_entries(profile_id,tree,parent,deleted,position);

INSERT INTO directory_versions SELECT * FROM old_versions;
INSERT INTO directory_entries SELECT * FROM old_entries;
DROP TABLE old_entries;
DROP TABLE old_versions;

CREATE TABLE reminders (
    id TEXT PRIMARY KEY NOT NULL,
    profile_id TEXT NOT NULL REFERENCES profile(id),
    title TEXT NOT NULL,
    description TEXT NOT NULL,
    due INTEGER,
    recurrence TEXT NOT NULL CHECK(recurrence IN ('','daily','weekly','monthly','yearly')),
    anchor_day INTEGER NOT NULL,
    predecessor TEXT UNIQUE REFERENCES reminders(id),
    completed INTEGER NOT NULL DEFAULT 0,
    notified INTEGER NOT NULL DEFAULT 0,
    deleted INTEGER NOT NULL DEFAULT 0,
    revision INTEGER NOT NULL DEFAULT 1,
    created_at TEXT NOT NULL,
    modified_at TEXT NOT NULL
) STRICT;
CREATE INDEX reminder_schedule ON reminders(profile_id,deleted,completed,notified,due);
