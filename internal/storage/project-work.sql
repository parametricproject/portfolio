INSERT INTO element_types VALUES('wb07.milestone'),('wb09.list');
CREATE TABLE element_work (
 id TEXT PRIMARY KEY REFERENCES focus_elements(id) ON DELETE CASCADE,
 payload TEXT NOT NULL CHECK(json_valid(payload))
) STRICT;
CREATE TABLE work_schedule (
 element_id TEXT NOT NULL REFERENCES element_work(id) ON DELETE CASCADE,
 item_id TEXT NOT NULL, date TEXT NOT NULL,time TEXT NOT NULL,
 notified INTEGER NOT NULL DEFAULT 0,
 PRIMARY KEY(element_id,item_id)
) STRICT;
CREATE TABLE work_occurrences (
 element_id TEXT NOT NULL REFERENCES element_work(id) ON DELETE CASCADE,
 item_id TEXT NOT NULL,anchor INTEGER NOT NULL,advanced INTEGER NOT NULL DEFAULT 0,
 PRIMARY KEY(element_id,item_id)
) STRICT;
ALTER TABLE preferences ADD COLUMN notification_time TEXT NOT NULL DEFAULT '09:00';
ALTER TABLE projects ADD COLUMN notifications INTEGER NOT NULL DEFAULT 1;
ALTER TABLE projects ADD COLUMN notification_revision INTEGER NOT NULL DEFAULT 1;
ALTER TABLE focuses ADD COLUMN notifications INTEGER;
ALTER TABLE directory_entries ADD COLUMN milestone_id TEXT;
CREATE TABLE work_delivery (
 element_id TEXT NOT NULL REFERENCES element_work(id) ON DELETE CASCADE,
 item_id TEXT NOT NULL,date TEXT NOT NULL,time TEXT NOT NULL,
 PRIMARY KEY(element_id,item_id,date,time)
) STRICT;
ALTER TABLE reminders ADD COLUMN date_only TEXT NOT NULL DEFAULT '';
