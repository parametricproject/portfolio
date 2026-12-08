package storage

import (
	"context"
	"errors"
	"portfolio/internal/core"
	"testing"
)

const testRequestID = "41863367-0df3-42b2-b684-4cef792331ba"

func TestGenesisLifecycle(t *testing.T) {
	ctx := context.Background()
	home := t.TempDir()
	open := func() (*Store, *core.Menu) {
		t.Helper()
		s, owner, err := Open(ctx, home)
		if err != nil {
			t.Fatal(err)
		}
		return s, core.NewMenu(owner, s)
	}
	s, m := open()
	defer func() { s.Close() }()
	p, err := m.CreateProject(ctx, "Project")
	if err != nil {
		t.Fatal(err)
	}
	enter := func(menu *core.Menu, p core.Project) core.FocusScope {
		t.Helper()
		before, err := menu.Projects(ctx)
		if err != nil {
			t.Fatal(err)
		}
		env := before.Environment
		if env.ProjectID == "" {
			env, err = menu.LaunchProject(ctx, p.ID, before.Projects[0].Revision, env.Revision)
		}
		if err != nil {
			t.Fatal(err)
		}
		snap, err := menu.Projects(ctx)
		if err != nil {
			t.Fatal(err)
		}
		return core.FocusScope{ProjectID: p.ID, WorkspaceID: snap.Workspaces.Selected, EnvironmentRevision: env.Revision, WorkspaceRevision: snap.Workspaces.Revision}
	}
	scope := enter(m, p)
	g := core.FocusCreation{RequestID: testRequestID, Revision: 1, Name: " Draft ", X: core.MaxViewportX, Y: 760}
	bad := g
	bad.Y++
	if _, err = m.CreateFocus(ctx, scope, bad); !errors.Is(err, core.ErrFocus) {
		t.Fatal(err)
	}
	// Force the last insert to fail. Focus, Element and ordering must all roll back.
	if _, err = s.db.Exec("CREATE TRIGGER abort_receipt BEFORE INSERT ON genesis_receipts BEGIN SELECT RAISE(ABORT,'injected'); END"); err != nil {
		t.Fatal(err)
	}
	if _, err = m.CreateFocus(ctx, scope, g); err == nil {
		t.Fatal("unexpected commit")
	}
	empty, err := m.Composition(ctx, scope)
	if err != nil || empty.Revision != 1 || len(empty.Entries) != 0 {
		t.Fatal(empty, err)
	}
	if _, err = s.db.Exec("DROP TRIGGER abort_receipt"); err != nil {
		t.Fatal(err)
	}
	snapBefore, err := m.Projects(ctx)
	if err != nil || len(snapBefore.Projects) != 0 || !snapBefore.ActiveProject.Initiated {
		t.Fatal(snapBefore, err)
	}
	type attempt struct {
		r core.FocusReceipt
		e error
	}
	ch := make(chan attempt, 2)
	for i := 0; i < 2; i++ {
		go func() { r, e := m.CreateFocus(ctx, scope, g); ch <- attempt{r, e} }()
	}
	a, b := <-ch, <-ch
	if a.e != nil || b.e != nil || a.r != b.r || a.r.FocusID == a.r.ElementID || !uuid7.MatchString(a.r.FocusID) || !uuid7.MatchString(a.r.ElementID) {
		t.Fatal(a, b)
	}
	receipt := a.r
	if !receipt.FirstInProject {
		t.Fatal(receipt)
	}
	if _, err = m.ReturnFromProject(ctx, p.ID, scope.EnvironmentRevision, true); !errors.Is(err, core.ErrConflict) {
		t.Fatal("stale discard", err)
	}
	bad = g
	bad.Body = "different"
	if _, err = m.CreateFocus(ctx, scope, bad); !errors.Is(err, core.ErrRequestID) {
		t.Fatal(err)
	}
	bad.RequestID = "41863367-0df3-42b2-b684-4cef792331bb"
	if _, err = m.CreateFocus(ctx, scope, bad); !errors.Is(err, core.ErrConflict) {
		t.Fatal(err)
	}
	if err = s.Close(); err != nil {
		t.Fatal(err)
	}
	s, m = open()
	scope = enter(m, p)
	got, err := m.Receipt(ctx, scope, g.RequestID)
	if err != nil || got != receipt {
		t.Fatal(got, err)
	}
	d, err := m.FocusDetail(ctx, scope, got.FocusID)
	if err != nil || d.Revision != 2 || len(d.Elements) != 1 || d.Elements[0].Body != "" || d.Elements[0].ID != got.ElementID || d.Elements[0].Type != "wb08.text" || d.Focus.Name != "Draft" || d.Focus.Rect != (core.Rect{Width: 480, Height: 320}) {
		t.Fatal(d, err)
	}

	foreign := scope
	foreign.WorkspaceID = newID()
	if _, err = m.FocusDetail(ctx, foreign, got.FocusID); !errors.Is(err, core.ErrEnvironment) {
		t.Fatal(err)
	}
	stale := scope
	stale.WorkspaceRevision++
	if _, err = m.Receipt(ctx, stale, g.RequestID); !errors.Is(err, core.ErrConflict) {
		t.Fatal(err)
	}
	rename := core.FocusChange{Action: "rename", FocusID: got.FocusID, Name: "Updated", Revision: 1}
	set, err := m.ChangeFocus(ctx, scope, rename)
	if err != nil || set.Revision != 2 || set.Entries[0].Revision != 2 {
		t.Fatal(set, err)
	}
	if _, err = m.ChangeFocus(ctx, scope, rename); !errors.Is(err, core.ErrConflict) {
		t.Fatal(err)
	}
	del := core.FocusChange{Action: "delete", FocusID: got.FocusID, Revision: 2, CompositionRevision: 2, Confirmation: "Updated", ElementCount: 2}
	if _, err = m.ChangeFocus(ctx, scope, del); !errors.Is(err, core.ErrFocus) {
		t.Fatal(err)
	}
	del.ElementCount = 1
	set, err = m.ChangeFocus(ctx, scope, del)
	if err != nil || len(set.Entries) != 0 || set.Revision != 3 {
		t.Fatal(set, err)
	}
	replay, err := m.CreateFocus(ctx, scope, g)
	if err != nil || replay != receipt {
		t.Fatal(replay, err)
	}
	if _, err = m.FocusDetail(ctx, scope, got.FocusID); !errors.Is(err, core.ErrFocusMissing) {
		t.Fatal(err)
	}
	g.RequestID = bad.RequestID
	g.Revision = 3
	g.InitialType = "empty"
	live, err := m.CreateFocus(ctx, scope, g)
	if err != nil {
		t.Fatal(err)
	}
	if live.FirstInProject {
		t.Fatal("repeated Genesis", live)
	}
	detail, err := m.FocusDetail(ctx, scope, live.FocusID)
	if err != nil || detail.Focus.Rect.X != g.X || detail.Focus.Rect.Y != g.Y {
		t.Fatal(detail, err)
	}
	_, err = m.ReturnFromProject(ctx, p.ID, scope.EnvironmentRevision, false)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = m.Receipt(ctx, scope, g.RequestID); !errors.Is(err, core.ErrEnvironment) {
		t.Fatal(err)
	}
	other, err := m.Create(ctx, "Other profile")
	if err != nil {
		t.Fatal(err)
	}
	snap, err := m.Projects(ctx)
	if err != nil {
		t.Fatal(err)
	}
	original, err := m.Profile(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = m.Switch(ctx, other.ID); err != nil {
		t.Fatal(err)
	}
	q, err := m.CreateProject(ctx, "Project")
	if err != nil {
		t.Fatal(err)
	}
	otherScope := enter(m, q)
	if _, err = m.FocusDetail(ctx, otherScope, live.FocusID); !errors.Is(err, core.ErrFocusMissing) {
		t.Fatal(err)
	}
	if _, err = m.Receipt(ctx, otherScope, g.RequestID); !errors.Is(err, core.ErrFocusMissing) {
		t.Fatal(err)
	}
	if _, err = m.ReturnFromProject(ctx, q.ID, otherScope.EnvironmentRevision, true); err != nil {
		t.Fatal(err)
	}
	if _, err = m.Switch(ctx, original.ID); err != nil {
		t.Fatal(err)
	}
	if err = m.DeleteProject(ctx, p.ID, p.Name, snap.Projects[0].Revision); err != nil {
		t.Fatal(err)
	}
	var n int
	if err = s.db.QueryRow("SELECT count(*) FROM focuses").Scan(&n); err != nil || n != 0 {
		t.Fatal(n, err)
	}
	if err = s.db.QueryRow("SELECT count(*) FROM composition_tombstones").Scan(&n); err != nil || n != 3 {
		t.Fatal(n, err)
	}
}

func TestSchemaTenCompositionRollback(t *testing.T) {
	ctx := context.Background()
	store, owner, err := Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	db := store.db
	project, err := store.CreateProject(ctx, owner, "Existing Project")
	if err != nil {
		t.Fatal(err)
	}
	before, err := store.Workspaces(ctx, owner, project.ID)
	if err != nil {
		t.Fatal(err)
	}
	// Reconstruct schema 10 in this isolated installation by removing only
	// schema 11 additions. Keep real pre-existing records and viewport state.
	restoreSchema13(t, db)
	_, err = db.Exec(`DROP INDEX projects_by_folder; ALTER TABLE projects DROP COLUMN folder_id; DROP TABLE project_folders; DROP INDEX one_initiation; ALTER TABLE projects DROP COLUMN initiated; DROP TRIGGER tombstone_focus; DROP TRIGGER delete_workspace_composition;
 DROP TABLE genesis_receipts; DROP TABLE composition_tombstones; DROP TABLE focus_elements; DROP TABLE focuses;
 ALTER TABLE workspaces DROP COLUMN composition_revision;
 UPDATE workspaces SET viewport_x=127,viewport_revision=4;
 PRAGMA user_version=10; CREATE TABLE genesis_receipts(collision INTEGER);`)
	if err != nil {
		t.Fatal(err)
	}
	upgrade := func() error {
		tx, e := db.BeginTx(ctx, nil)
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
		t.Fatal("expected collision")
	}
	var version, n int
	if err = db.QueryRow("PRAGMA user_version").Scan(&version); err != nil || version != 10 {
		t.Fatal(version, err)
	}
	if err = db.QueryRow("SELECT count(*) FROM pragma_table_info('workspaces') WHERE name='composition_revision'").Scan(&n); err != nil || n != 0 {
		t.Fatal(n, err)
	}
	if _, err = db.Exec("DROP TABLE genesis_receipts"); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if err = upgrade(); err != nil {
			t.Fatal(err)
		}
	}
	after, err := store.Workspaces(ctx, owner, project.ID)
	if err != nil || before.Selected != after.Selected || before.Revision != after.Revision || after.Viewport.X != 127 || after.Viewport.Revision != 4 {
		t.Fatal(after, err)
	}
	saved, err := store.ReadProject(ctx, owner, project.ID)
	if err != nil || saved.Initiated || saved.ID != project.ID || saved.Name != project.Name || saved.ModifiedAt != project.ModifiedAt || saved.Revision != project.Revision {
		t.Fatal(saved, err)
	}
	if err = db.QueryRow("SELECT composition_revision FROM workspaces WHERE id=?", after.Selected).Scan(&n); err != nil || n != 1 {
		t.Fatal(n, err)
	}
}
