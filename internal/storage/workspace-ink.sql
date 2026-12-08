CREATE TABLE workspace_ink (
 workspace_id TEXT PRIMARY KEY REFERENCES workspaces(id) ON DELETE CASCADE,
 revision INTEGER NOT NULL DEFAULT 1 CHECK(revision>=1),
 floor INTEGER NOT NULL DEFAULT 0 CHECK(floor>=0),
 cursor INTEGER NOT NULL DEFAULT 0 CHECK(cursor>=floor),
 tip INTEGER NOT NULL DEFAULT 0 CHECK(tip>=cursor AND tip-floor<=64 AND tip<revision)
) STRICT;
CREATE TABLE workspace_marks (
 id TEXT PRIMARY KEY,
 workspace_id TEXT NOT NULL REFERENCES workspace_ink(workspace_id) ON DELETE CASCADE,
 born INTEGER NOT NULL CHECK(born>=1),
 erased INTEGER CHECK(erased>born),
 payload TEXT NOT NULL CHECK(length(CAST(payload AS BLOB)) BETWEEN 1 AND 131072),
 UNIQUE(workspace_id,born)
) STRICT;
CREATE TRIGGER delete_workspace_ink AFTER UPDATE OF deleted ON workspaces
WHEN NEW.deleted=1 AND OLD.deleted=0 BEGIN
 DELETE FROM workspace_ink WHERE workspace_id=NEW.id;
END;
