CREATE TABLE profiles (
    id TEXT PRIMARY KEY NOT NULL,
    state TEXT NOT NULL CHECK (state IN ('initializing','ready')),
    active INTEGER NOT NULL CHECK (active IN (0,1))
) STRICT;
CREATE UNIQUE INDEX one_active_profile ON profiles(active) WHERE active=1;
