CREATE TABLE context_links(
 id TEXT PRIMARY KEY NOT NULL, context TEXT NOT NULL CHECK(context IN ('overlay','skills','interests','notes','reminders')),
 owner_id TEXT NOT NULL,target_id TEXT NOT NULL REFERENCES native_sources(id),label TEXT NOT NULL,
 revision INTEGER NOT NULL CHECK(revision>0),UNIQUE(context,owner_id,target_id)
) STRICT;
CREATE INDEX context_links_target ON context_links(target_id);
CREATE TRIGGER remove_entry_links AFTER UPDATE OF deleted ON directory_entries WHEN NEW.deleted=1 BEGIN
 DELETE FROM context_links WHERE context=NEW.tree AND owner_id=NEW.id;
END;
CREATE TRIGGER remove_reminder_links AFTER UPDATE OF deleted ON reminders WHEN NEW.deleted=1 BEGIN
 DELETE FROM context_links WHERE context='reminders' AND owner_id=NEW.id;
END;
CREATE TABLE countdown(singleton INTEGER PRIMARY KEY CHECK(singleton=1),state TEXT NOT NULL CHECK(state IN ('idle','running','paused','completed')),
 revision INTEGER NOT NULL CHECK(revision>0), deadline INTEGER NOT NULL, remaining INTEGER NOT NULL CHECK(remaining BETWEEN 0 AND 604800),
 CHECK((state='running')=(deadline>0)),CHECK((state='paused')=(remaining>0))) STRICT;
INSERT INTO countdown VALUES(1,'idle',1,0,0);
