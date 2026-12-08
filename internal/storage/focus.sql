ALTER TABLE workspaces ADD COLUMN composition_revision INTEGER NOT NULL DEFAULT 1 CHECK(composition_revision >= 1);
CREATE TABLE focuses (
 id TEXT PRIMARY KEY NOT NULL,
 workspace_id TEXT NOT NULL REFERENCES workspaces(id),
 first_element_id TEXT NOT NULL,
 name TEXT NOT NULL, x INTEGER NOT NULL CHECK(x BETWEEN 0 AND 1099511627776),
 y INTEGER NOT NULL CHECK(y >= 0), width INTEGER NOT NULL CHECK(width BETWEEN 160 AND 9007199254740991-x),
 height INTEGER NOT NULL CHECK(height BETWEEN 96 AND 1080-y),
 position INTEGER NOT NULL, revision INTEGER NOT NULL DEFAULT 1 CHECK(revision>=1),
 created_at TEXT NOT NULL, modified_at TEXT NOT NULL,
 UNIQUE(workspace_id,position),
 FOREIGN KEY(first_element_id,id) REFERENCES focus_elements(id,focus_id) DEFERRABLE INITIALLY DEFERRED
) STRICT;
CREATE TABLE focus_elements (
 id TEXT PRIMARY KEY NOT NULL, focus_id TEXT NOT NULL REFERENCES focuses(id) ON DELETE CASCADE,
 type TEXT NOT NULL CHECK(type='wb08.text'),
 x INTEGER NOT NULL, y INTEGER NOT NULL, width INTEGER NOT NULL CHECK(width>0), height INTEGER NOT NULL CHECK(height>0),
 position INTEGER NOT NULL, body TEXT NOT NULL CHECK(length(CAST(body AS BLOB))<=16384),
 content_revision INTEGER NOT NULL DEFAULT 1 CHECK(content_revision>=1),
 UNIQUE(id,focus_id), UNIQUE(focus_id,position)
) STRICT;
CREATE TABLE genesis_receipts (
 workspace_id TEXT NOT NULL REFERENCES workspaces(id), request_id TEXT NOT NULL,
 digest BLOB NOT NULL, focus_id TEXT NOT NULL, element_id TEXT NOT NULL,
 PRIMARY KEY(workspace_id,request_id)
) STRICT;
CREATE TABLE composition_tombstones (
 id TEXT PRIMARY KEY NOT NULL, parent_id TEXT NOT NULL, kind TEXT NOT NULL,
 revision INTEGER NOT NULL, deleted_at TEXT NOT NULL
) STRICT;
CREATE TRIGGER tombstone_focus BEFORE DELETE ON focuses BEGIN
 INSERT INTO composition_tombstones VALUES(OLD.id,OLD.workspace_id,'focus',OLD.revision+1,strftime('%Y-%m-%dT%H:%M:%fZ','now'));
 INSERT INTO composition_tombstones SELECT id,focus_id,type,content_revision+1,strftime('%Y-%m-%dT%H:%M:%fZ','now') FROM focus_elements WHERE focus_id=OLD.id;
END;
CREATE TRIGGER delete_workspace_composition AFTER UPDATE OF deleted ON workspaces WHEN NEW.deleted=1 AND OLD.deleted=0 BEGIN
 DELETE FROM focuses WHERE workspace_id=NEW.id;
END;
