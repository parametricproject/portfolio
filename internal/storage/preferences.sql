CREATE TABLE preferences (
    profile_id TEXT PRIMARY KEY REFERENCES profile(id),
    bindings TEXT NOT NULL,
    overlay_hints INTEGER NOT NULL CHECK (overlay_hints IN (0,1)),
    revision INTEGER NOT NULL CHECK (revision>0)
) STRICT;
