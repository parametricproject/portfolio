CREATE TABLE project_folders (
    id TEXT PRIMARY KEY NOT NULL,
    profile_id TEXT NOT NULL REFERENCES profile(id),
    parent_id TEXT REFERENCES project_folders(id),
    name TEXT NOT NULL,
    revision INTEGER NOT NULL DEFAULT 1 CHECK(revision>=1),
    deleted INTEGER NOT NULL DEFAULT 0 CHECK(deleted IN (0,1))
) STRICT;
CREATE INDEX project_folder_children ON project_folders(profile_id,parent_id,deleted);
ALTER TABLE projects ADD COLUMN folder_id TEXT REFERENCES project_folders(id);
CREATE INDEX projects_by_folder ON projects(folder_id,deleted);
