package storage

import (
	"context"
	"errors"
	"testing"

	"portfolio/internal/core"
)

func TestProjectFolderLifecycle(t *testing.T) {
	ctx := context.Background()
	home := t.TempDir()
	store, owner, err := Open(ctx, home)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { store.Close() }()
	m := core.NewMenu(owner, store)
	write := func(c core.FolderCommand, want error) core.ProjectFolder {
		t.Helper()
		f, e := m.WriteProjectFolder(ctx, c)
		if !errors.Is(e, want) {
			t.Fatalf("%s: %v, want %v", c.Action, e, want)
		}
		return f
	}
	parent := write(core.FolderCommand{Action: "create", Name: "Parent"}, nil)
	child := write(core.FolderCommand{Action: "create", Name: "Child", ParentID: &parent.ID}, nil)
	write(core.FolderCommand{Action: "move", ID: parent.ID, Revision: 1, ParentID: &child.ID}, core.ErrProject)
	write(core.FolderCommand{Action: "delete", ID: parent.ID, Revision: 1, Confirmation: "Parent"}, core.ErrProject)
	project, err := m.CreateProjectInFolder(ctx, "Draft", child.ID)
	if err != nil {
		t.Fatal(err)
	}
	snap, err := m.Projects(ctx)
	if err != nil || len(snap.Projects) != 0 || snap.ActiveProject.FolderID != child.ID {
		t.Fatal(snap, err)
	}
	write(core.FolderCommand{Action: "create", Name: "While open"}, core.ErrEnvironment)
	scope := core.FocusScope{ProjectID: project.ID, WorkspaceID: snap.Workspaces.Selected, EnvironmentRevision: snap.Environment.Revision, WorkspaceRevision: snap.Workspaces.Revision}
	first, err := m.CreateFocus(ctx, scope, core.FocusCreation{RequestID: testRequestID, Revision: 1, Body: "Original"})
	if err != nil {
		t.Fatal(err)
	}
	snap, err = m.Projects(ctx)
	if err != nil || len(snap.Projects) != 1 || snap.Projects[0].ID != project.ID || snap.Projects[0].FolderID != child.ID {
		t.Fatal(snap, err)
	}
	if _, err = m.ReturnFromProject(ctx, project.ID, scope.EnvironmentRevision, false); err != nil {
		t.Fatal(err)
	}
	write(core.FolderCommand{Action: "delete", ID: child.ID, Revision: 1, Confirmation: "Child"}, core.ErrProject)
	root := ""
	child = write(core.FolderCommand{Action: "move", ID: child.ID, Revision: 1, ParentID: &root}, nil)
	write(core.FolderCommand{Action: "rename", ID: child.ID, Name: "Stale", Revision: 1}, core.ErrConflict)
	child = write(core.FolderCommand{Action: "rename", ID: child.ID, Name: "Renamed", Revision: child.Revision}, nil)
	if _, err = m.MoveProject(ctx, project.ID, parent.ID, 1); !errors.Is(err, core.ErrConflict) {
		t.Fatal(err)
	}
	moved, err := m.MoveProject(ctx, project.ID, parent.ID, snap.Projects[0].Revision)
	if err != nil {
		t.Fatal(err)
	}
	write(core.FolderCommand{Action: "delete", ID: child.ID, Confirmation: "Wrong", Revision: child.Revision}, core.ErrProject)
	write(core.FolderCommand{Action: "delete", ID: child.ID, Confirmation: child.Name, Revision: child.Revision}, nil)
	if _, err = m.MoveProject(ctx, project.ID, child.ID, moved.Revision); !errors.Is(err, core.ErrProjectMissing) {
		t.Fatal(err)
	}
	if err = store.Close(); err != nil {
		t.Fatal(err)
	}
	store, owner, err = Open(ctx, home)
	if err != nil {
		t.Fatal(err)
	}
	m = core.NewMenu(owner, store)
	snap, err = m.Projects(ctx)
	if err != nil || len(snap.Folders) != 1 || snap.Folders[0] != parent || len(snap.Projects) != 1 || snap.Projects[0] != moved {
		t.Fatal(snap, err)
	}
	env, err := m.LaunchProject(ctx, moved.ID, moved.Revision, snap.Environment.Revision)
	if err != nil {
		t.Fatal(err)
	}
	scope.EnvironmentRevision = env.Revision
	detail, err := m.FocusDetail(ctx, scope, first.FocusID)
	if err != nil || detail.Elements[0].Body != "Original" {
		t.Fatal(detail, err)
	}
	if _, err = m.ReturnFromProject(ctx, project.ID, env.Revision, false); err != nil {
		t.Fatal(err)
	}
	other, err := m.Create(ctx, "Other")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = m.Switch(ctx, other.ID); err != nil {
		t.Fatal(err)
	}
	snap, err = m.Projects(ctx)
	if err != nil || len(snap.Folders) != 0 || len(snap.Projects) != 0 {
		t.Fatal(snap, err)
	}
	write(core.FolderCommand{Action: "create", Name: "Foreign", ParentID: &parent.ID}, core.ErrProjectMissing)
	if _, err = m.CreateProjectInFolder(ctx, "Foreign", parent.ID); !errors.Is(err, core.ErrProjectMissing) {
		t.Fatal(err)
	}
}

func TestProjectFolderUpgradeRollback(t *testing.T) {
	ctx := context.Background()
	s, owner, err := Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	before, err := existingProject(ctx, s, owner, "Existing")
	if err != nil {
		t.Fatal(err)
	}
	ws, err := s.Workspaces(ctx, owner, before.ID)
	if err != nil {
		t.Fatal(err)
	}
	restoreSchema13(t, s.db)
	_, err = s.db.Exec(`DROP INDEX projects_by_folder; ALTER TABLE projects DROP COLUMN folder_id; DROP TABLE project_folders;
 PRAGMA user_version=12; CREATE INDEX projects_by_folder ON projects(name)`)
	if err != nil {
		t.Fatal(err)
	}
	upgrade := func() error {
		tx, e := s.db.BeginTx(ctx, nil)
		if e != nil {
			return e
		}
		defer tx.Rollback()
		if e = migrate(ctx, tx, 0x504f5250, profileSchema, false); e != nil {
			return e
		}
		return tx.Commit()
	}
	if err = upgrade(); err == nil {
		t.Fatal("expected index collision")
	}
	var n int
	if err = s.db.QueryRow("PRAGMA user_version").Scan(&n); err != nil || n != 12 {
		t.Fatal(n, err)
	}
	if err = s.db.QueryRow("SELECT count(*) FROM sqlite_schema WHERE name='project_folders'").Scan(&n); err != nil || n != 0 {
		t.Fatal(n, err)
	}
	if _, err = s.db.Exec("DROP INDEX projects_by_folder"); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if err = upgrade(); err != nil {
			t.Fatal(err)
		}
	}
	snap, err := core.NewMenu(owner, s).Projects(ctx)
	if err != nil || len(snap.Folders) != 0 || len(snap.Projects) != 1 || snap.Projects[0] != before {
		t.Fatal(snap, err)
	}
	after, err := s.Workspaces(ctx, owner, before.ID)
	if err != nil || after.Selected != ws.Selected || after.Viewport != ws.Viewport {
		t.Fatal(after, err)
	}
}
