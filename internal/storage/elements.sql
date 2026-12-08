-- Copy the pre-existing composition before rebuilding its cyclic parent/child
-- constraints. All statements, including foreign key checks, share migrate's transaction.
CREATE TEMP TABLE preserved_focus AS SELECT * FROM focuses;
CREATE TEMP TABLE preserved_element AS SELECT * FROM focus_elements;
DROP TRIGGER tombstone_focus;
DELETE FROM focuses;
DROP TABLE focus_elements;
CREATE TABLE element_types(type TEXT PRIMARY KEY NOT NULL) STRICT;
INSERT INTO element_types VALUES('wb08.text');
CREATE TABLE focus_elements (
 id TEXT PRIMARY KEY NOT NULL, focus_id TEXT NOT NULL REFERENCES focuses(id) ON DELETE CASCADE,
 type TEXT NOT NULL REFERENCES element_types(type), x INTEGER NOT NULL,y INTEGER NOT NULL,
 width INTEGER NOT NULL CHECK(width>0),height INTEGER NOT NULL CHECK(height>0),
 position INTEGER NOT NULL,content_revision INTEGER NOT NULL DEFAULT 1 CHECK(content_revision>=1),
 rotation INTEGER NOT NULL DEFAULT 0 CHECK(rotation BETWEEN 0 AND 359),group_id TEXT NOT NULL DEFAULT '',
 locked INTEGER NOT NULL DEFAULT 0 CHECK(locked IN(0,1)), UNIQUE(id,focus_id),UNIQUE(focus_id,position)
) STRICT;
CREATE TABLE element_text (
 id TEXT PRIMARY KEY NOT NULL REFERENCES focus_elements(id) ON DELETE CASCADE,
 body TEXT NOT NULL CHECK(length(CAST(body AS BLOB))<=16384),spans TEXT NOT NULL DEFAULT '[]'
) STRICT;
INSERT INTO focuses SELECT * FROM preserved_focus;
INSERT INTO focus_elements(id,focus_id,type,x,y,width,height,position,content_revision)
 SELECT id,focus_id,type,x,y,width,height,position,content_revision FROM preserved_element;
INSERT INTO element_text(id,body) SELECT id,body FROM preserved_element;
DROP TABLE preserved_focus;
DROP TABLE preserved_element;
CREATE TRIGGER tombstone_focus BEFORE DELETE ON focuses BEGIN
 INSERT INTO composition_tombstones VALUES(OLD.id,OLD.workspace_id,'focus',OLD.revision+1,strftime('%Y-%m-%dT%H:%M:%fZ','now'));
 INSERT INTO composition_tombstones SELECT id,focus_id,type,content_revision+1,strftime('%Y-%m-%dT%H:%M:%fZ','now') FROM focus_elements WHERE focus_id=OLD.id;
END;
CREATE TABLE native_sources (
 id TEXT PRIMARY KEY NOT NULL,kind TEXT NOT NULL CHECK(kind IN ('domain','schema','entity','attribute','file','folder')),
 parent_id TEXT REFERENCES native_sources(id),schema_id TEXT REFERENCES native_sources(id),
 name TEXT NOT NULL,alias TEXT NOT NULL DEFAULT '',value_type TEXT NOT NULL DEFAULT '',
 value TEXT NOT NULL DEFAULT '', size INTEGER NOT NULL DEFAULT 0,sha256 TEXT NOT NULL DEFAULT '',
 revision INTEGER NOT NULL DEFAULT 1,deleted INTEGER NOT NULL DEFAULT 0
) STRICT;
CREATE UNIQUE INDEX live_source_name ON native_sources(kind,ifnull(parent_id,''),name COLLATE NOCASE) WHERE deleted=0;
CREATE UNIQUE INDEX managed_sibling_name ON native_sources(ifnull(parent_id,''),name COLLATE NOCASE) WHERE deleted=0 AND kind IN ('file','folder');
CREATE UNIQUE INDEX live_schema_attribute ON native_sources(parent_id,schema_id) WHERE deleted=0 AND schema_id IS NOT NULL;
CREATE TABLE element_references (
 element_id TEXT NOT NULL REFERENCES focus_elements(id) ON DELETE CASCADE,
 source_id TEXT NOT NULL REFERENCES native_sources(id),PRIMARY KEY(element_id,source_id)
) STRICT;
CREATE TABLE source_file_jobs (
 id TEXT PRIMARY KEY NOT NULL REFERENCES native_sources(id),
 operation TEXT NOT NULL CHECK(operation IN ('import','delete')),data BLOB
) STRICT;
