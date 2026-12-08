ALTER TABLE projects ADD COLUMN workspace_revision INTEGER NOT NULL DEFAULT 1;
ALTER TABLE projects ADD COLUMN selected_workspace TEXT NOT NULL DEFAULT '';
CREATE TABLE workspaces (
    id TEXT PRIMARY KEY NOT NULL,
    project_id TEXT NOT NULL REFERENCES projects(id),
    name TEXT NOT NULL,
    position INTEGER NOT NULL,
    created_at TEXT NOT NULL,
    modified_at TEXT NOT NULL,
    revision INTEGER NOT NULL DEFAULT 1 CHECK(revision>=1),
    deleted INTEGER NOT NULL DEFAULT 0 CHECK(deleted IN (0,1))
) STRICT;
CREATE INDEX workspace_order ON workspaces(project_id,deleted,position);
CREATE TRIGGER delete_project_workspaces AFTER UPDATE OF deleted ON projects
WHEN NEW.deleted=1 AND OLD.deleted=0 BEGIN
    UPDATE workspaces SET deleted=1,name='',position=0,modified_at=NEW.modified_at,revision=revision+1 WHERE project_id=NEW.id AND deleted=0;
    UPDATE projects SET selected_workspace='' WHERE id=NEW.id;
END;
