package storage

import (
	"context"
	"errors"
	"testing"

	"portfolio/internal/core"
)

func TestInterruptedProjectInitiation(t *testing.T) {
	ctx := context.Background()
	home := t.TempDir()
	s, owner, err := Open(ctx, home)
	if err != nil {
		t.Fatal(err)
	}
	m := core.NewMenu(owner, s)
	p, err := m.CreateProject(ctx, "Interrupted")
	if err != nil || !p.Initiated {
		t.Fatal(p, err)
	}
	snap, err := m.Projects(ctx)
	if err != nil || len(snap.Projects) != 0 || snap.ActiveProject == nil || *snap.ActiveProject != p {
		t.Fatal(snap, err)
	}
	initial := snap.Workspaces.Selected
	if err = s.Close(); err != nil {
		t.Fatal(err)
	}
	s, owner, err = Open(ctx, home)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	m = core.NewMenu(owner, s)
	snap, err = m.Projects(ctx)
	if err != nil || snap.ActiveProject == nil || *snap.ActiveProject != p || snap.Workspaces.Selected != initial || len(snap.Projects) != 0 {
		t.Fatal(snap, err)
	}
	if _, err = m.CreateProject(ctx, "Duplicate"); !errors.Is(err, core.ErrEnvironment) {
		t.Fatal(err)
	}
	if _, err = m.ReturnFromProject(ctx, p.ID, snap.Environment.Revision, false); !errors.Is(err, core.ErrConflict) {
		t.Fatal(err)
	}
	if _, err = m.ReturnFromProject(ctx, p.ID, snap.Environment.Revision, true); err != nil {
		t.Fatal(err)
	}
	snap, err = m.Projects(ctx)
	if err != nil || snap.ActiveProject != nil || len(snap.Projects) != 0 || snap.Environment.ProjectID != "" {
		t.Fatal(snap, err)
	}
	if _, err = s.ReadProject(ctx, owner, p.ID); !errors.Is(err, core.ErrProjectMissing) {
		t.Fatal(err)
	}
}

func TestSchemaElevenDiscoveryRollbackRetry(t *testing.T) {
	ctx := context.Background()
	s, owner, err := Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	empty, err := existingProject(ctx, s, owner, "Empty")
	if err != nil {
		t.Fatal(err)
	}
	menu := core.NewMenu(owner, s)
	project, err := menu.CreateProject(ctx, "Populated")
	if err != nil {
		t.Fatal(err)
	}
	snap, err := menu.Projects(ctx)
	if err != nil {
		t.Fatal(err)
	}
	scope := core.FocusScope{ProjectID: project.ID, WorkspaceID: snap.Workspaces.Selected, EnvironmentRevision: snap.Environment.Revision, WorkspaceRevision: snap.Workspaces.Revision}
	receipt, err := menu.CreateFocus(ctx, scope, core.FocusCreation{Revision: 1, RequestID: testRequestID, Name: "Original", Body: "Consumer text"})
	if err != nil {
		t.Fatal(err)
	}
	project, err = s.ReadProject(ctx, owner, project.ID)
	if err != nil {
		t.Fatal(err)
	}
	restoreSchema13(t, s.db)
	if _, err = s.db.Exec(`DROP INDEX projects_by_folder; ALTER TABLE projects DROP COLUMN folder_id; DROP TABLE project_folders; DROP INDEX one_initiation; ALTER TABLE projects DROP COLUMN initiated;
 ALTER TABLE genesis_receipts DROP COLUMN first_in_project;
 PRAGMA user_version=11;CREATE INDEX one_initiation ON projects(name)`); err != nil {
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
		t.Fatal("expected name collision")
	}
	var v, n int
	if err = s.db.QueryRow("PRAGMA user_version").Scan(&v); err != nil || v != 11 {
		t.Fatal(v, err)
	}
	if err = s.db.QueryRow("SELECT count(*) FROM pragma_table_info('projects') WHERE name='initiated'").Scan(&n); err != nil || n != 0 {
		t.Fatal(n, err)
	}
	if _, err = s.db.Exec("DROP INDEX one_initiation"); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if err = upgrade(); err != nil {
			t.Fatal(err)
		}
	}
	listed, err := s.ListProjects(ctx, owner)
	if err != nil || len(listed) != 2 || listed[0] != empty || listed[1] != project {
		t.Fatal(listed, err)
	}
	detail, err := menu.FocusDetail(ctx, scope, receipt.FocusID)
	if err != nil || detail.Focus.Name != "Original" || detail.Elements[0].Body != "Consumer text" || detail.Elements[0].ID != receipt.ElementID {
		t.Fatal(detail, err)
	}
	old, err := menu.Receipt(ctx, scope, testRequestID)
	if err != nil || old.FirstInProject || old.FocusID != receipt.FocusID {
		t.Fatal(old, err)
	}
	if _, err = menu.ReturnFromProject(ctx, project.ID, scope.EnvironmentRevision, false); err != nil {
		t.Fatal(err)
	}
	menuSnap, err := menu.Projects(ctx)
	if err != nil {
		t.Fatal(err)
	}
	env, err := menu.LaunchProject(ctx, empty.ID, empty.Revision, menuSnap.Environment.Revision)
	if err != nil {
		t.Fatal(err)
	}
	menuSnap, err = menu.Projects(ctx)
	if err != nil {
		t.Fatal(err)
	}
	originalWorkspace := menuSnap.Workspaces.Selected
	chosen, err := menu.ChangeWorkspace(ctx, core.WorkspaceChange{Action: "create", Name: "Other", ProjectID: empty.ID, EnvironmentRevision: &env.Revision, Revision: menuSnap.Workspaces.Revision})
	if err != nil || chosen.Selected == originalWorkspace {
		t.Fatal(chosen, err)
	}
	menuSnap, err = menu.Projects(ctx)
	if err != nil || menuSnap.Workspaces.Selected != chosen.Selected {
		t.Fatal(menuSnap, err)
	}
	legacyScope := core.FocusScope{ProjectID: empty.ID, WorkspaceID: menuSnap.Workspaces.Selected, WorkspaceRevision: menuSnap.Workspaces.Revision, EnvironmentRevision: env.Revision}
	first, err := menu.CreateFocus(ctx, legacyScope, core.FocusCreation{RequestID: testRequestID, Revision: 1, X: 920, Y: 200})
	if err != nil || !first.FirstInProject {
		t.Fatal(first, err)
	}
	legacyFocus, err := menu.FocusDetail(ctx, legacyScope, first.FocusID)
	if err != nil || legacyFocus.Focus.WorkspaceID != chosen.Selected || legacyFocus.Focus.Rect.X != 0 || legacyFocus.Focus.Rect.Y != 0 {
		t.Fatal(legacyFocus, err)
	}
	stillListed, err := s.ReadProject(ctx, owner, empty.ID)
	if err != nil || stillListed != empty {
		t.Fatal("legacy Project was republished", stillListed, err)
	}

}
