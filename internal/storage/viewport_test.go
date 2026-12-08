package storage

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	"portfolio/internal/core"
)

func TestIndependentViewportWrites(t *testing.T) {
	ctx := context.Background()
	s, owner, err := Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	menu := core.NewMenu(owner, s)
	create := func(name string) core.Project {
		t.Helper()
		active, _ := menu.Profile(ctx)
		p, err := existingProject(ctx, s, active.ID, name)
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	snapshot := func() core.ProjectSnapshot {
		t.Helper()
		p, err := menu.Projects(ctx)
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	enter := func(p core.Project) core.WorkspaceSet {
		t.Helper()
		_, err := menu.LaunchProject(ctx, p.ID, p.Revision, snapshot().Environment.Revision)
		if err != nil {
			t.Fatal(err)
		}
		return *snapshot().Workspaces
	}
	leave := func() {
		t.Helper()
		env := snapshot().Environment
		if _, err := menu.ReturnFromProject(ctx, env.ProjectID, env.Revision, false); err != nil {
			t.Fatal(err)
		}
	}
	first, other := create("One"), create("Two")
	set := enter(first)
	change := core.ViewportChange{ProjectID: first.ID, WorkspaceID: set.Selected, WorkspaceRevision: set.Revision, EnvironmentRevision: snapshot().Environment.Revision, Viewport: set.Viewport}
	initial := core.Viewport{Zoom: 100, Revision: 1}
	if set.Viewport != initial {
		t.Fatal(set)
	}
	for _, invalid := range []core.Viewport{{X: -1, Zoom: 100, Revision: 1}, {X: core.MaxViewportX + 1, Zoom: 100, Revision: 1}, {Zoom: .49, Height: 540, Revision: 1}, {Zoom: 2.01, Height: 540, Revision: 1}, {Zoom: 1, Height: 540, Y: 541, Revision: 1}, {Zoom: 1, Height: 540, Y: -1, Revision: 1}} {
		bad := change
		bad.Viewport = invalid
		if _, err := menu.SaveViewport(ctx, bad); !errors.Is(err, core.ErrWorkspace) {
			t.Fatal(err)
		}
	}
	change.X = core.MaxViewportX
	change.Height = 540
	change.Y = 540
	change.Zoom = 1
	saved, err := menu.SaveViewport(ctx, change)
	if err != nil || saved.Revision != 2 {
		t.Fatal(saved, err)
	}
	if current := snapshot().Workspaces; current.Viewport != saved || current.Revision != set.Revision {
		t.Fatal(current)
	}
	if _, err = menu.SaveViewport(ctx, change); !errors.Is(err, core.ErrConflict) {
		t.Fatal(err)
	}
	change.Revision = saved.Revision
	op := core.WorkspaceChange{ProjectID: first.ID, EnvironmentRevision: &change.EnvironmentRevision, Revision: set.Revision, Action: "create", Name: "Second workspace"}
	second, err := menu.ChangeWorkspace(ctx, op)
	if err != nil || second.Viewport != initial {
		t.Fatal(second, err)
	}
	if _, err = menu.SaveViewport(ctx, change); !errors.Is(err, core.ErrConflict) {
		t.Fatal(err)
	}
	secondView := change
	secondView.WorkspaceID = second.Selected
	secondView.WorkspaceRevision = second.Revision
	secondView.Viewport = core.Viewport{X: 42, Zoom: .5, Height: 540, Revision: 1}
	if _, err = menu.SaveViewport(ctx, secondView); err != nil {
		t.Fatal(err)
	}
	op.Action = "select"
	op.ID = set.Selected
	op.Revision = second.Revision
	again, err := menu.ChangeWorkspace(ctx, op)
	if err != nil || again.Viewport != saved {
		t.Fatal(again, err)
	}
	if _, err = menu.SaveViewport(ctx, change); !errors.Is(err, core.ErrConflict) {
		t.Fatal("stale selection epoch", err)
	}
	leave()
	otherSet := enter(other)
	if _, err = menu.SaveViewport(ctx, change); !errors.Is(err, core.ErrEnvironment) {
		t.Fatal(err)
	}
	foreign := change
	foreign.ProjectID = other.ID
	foreign.EnvironmentRevision = snapshot().Environment.Revision
	foreign.WorkspaceRevision = otherSet.Revision
	if _, err = menu.SaveViewport(ctx, foreign); !errors.Is(err, core.ErrConflict) {
		t.Fatal(err)
	}
	leave()
	another, err := menu.Create(ctx, "Other profile")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = menu.Switch(ctx, another.ID); err != nil {
		t.Fatal(err)
	}
	p := create("Other context")
	own := enter(p)
	foreign.ProjectID = p.ID
	foreign.EnvironmentRevision = snapshot().Environment.Revision
	foreign.WorkspaceRevision = own.Revision
	if _, err = menu.SaveViewport(ctx, foreign); !errors.Is(err, core.ErrConflict) {
		t.Fatal(err)
	}
	if snapshot().Workspaces.Viewport != initial {
		t.Fatal("foreign write changed viewport")
	}
}

func TestViewportSchemaEightRollbackAndRetry(t *testing.T) {
	ctx := context.Background()
	db, err := openDB(filepath.Join(t.TempDir(), "profile.db"), true)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	_, err = db.Exec(profileSchema + profileUpgrade + directoryUpgrade + notesReminderUpgrade + projectUpgrade + workspaceUpgrade + `
 INSERT INTO profile VALUES(1,'owner','Owner',1,'created','modified');
 INSERT INTO projects(id,profile_id,name,revision,created_at,modified_at,selected_workspace,workspace_revision)
 VALUES('p','owner','Project',4,'created','modified','b',7);
 INSERT INTO workspaces(id,project_id,name,position,created_at,modified_at) VALUES('a','p','First',1,'before','after'),('b','p','Last',2,'before','after');
 PRAGMA application_id=0x504f5250; PRAGMA user_version=8;
 CREATE TRIGGER clear_deleted_viewport AFTER INSERT ON workspaces BEGIN SELECT 1; END;`)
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
		t.Fatal("expected migration collision")
	}
	var version, n int
	if err = db.QueryRow("PRAGMA user_version").Scan(&version); err != nil || version != 8 {
		t.Fatal(version, err)
	}
	if err = db.QueryRow("SELECT count(*) FROM pragma_table_info('workspaces') WHERE name LIKE 'viewport_%'").Scan(&n); err != nil || n != 0 {
		t.Fatal(n, err)
	}
	if _, err = db.Exec("DROP TRIGGER clear_deleted_viewport"); err != nil {
		t.Fatal(err)
	}
	if err = upgrade(); err != nil {
		t.Fatal(err)
	}
	if err = upgrade(); err != nil {
		t.Fatal(err)
	}
	s := &Store{db: db}
	set, err := s.Workspaces(ctx, "owner", "p")
	if err != nil || len(set.Entries) != 2 || set.Entries[0].ID != "a" || set.Selected != "b" || set.Revision != 7 || set.Viewport != (core.Viewport{Revision: 1, Zoom: 100}) {
		t.Fatal(set, err)
	}
}

func TestSchemaNineViewportUpgrade(t *testing.T) {
	ctx := context.Background()
	db, err := openDB(filepath.Join(t.TempDir(), "legacy.db"), true)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	_, err = db.Exec(profileSchema + profileUpgrade + directoryUpgrade + notesReminderUpgrade + projectUpgrade + workspaceUpgrade + `
 ALTER TABLE workspaces ADD COLUMN viewport_x INTEGER NOT NULL DEFAULT 0;
 ALTER TABLE workspaces ADD COLUMN viewport_zoom INTEGER NOT NULL DEFAULT 100;
 ALTER TABLE workspaces ADD COLUMN viewport_revision INTEGER NOT NULL DEFAULT 1;
 CREATE TRIGGER clear_deleted_viewport AFTER UPDATE OF deleted ON workspaces BEGIN SELECT 1;END;
 INSERT INTO profile VALUES(1,'owner','Owner',1,'created','modified');
 INSERT INTO projects(id,profile_id,name,revision,created_at,modified_at,selected_workspace) VALUES('p','owner','Project',1,'before','after','w');
 INSERT INTO workspaces(id,project_id,name,position,created_at,modified_at,viewport_x,viewport_zoom,viewport_revision)
 VALUES('w','p','Workspace',0,'before','after',7123,75,9);
 PRAGMA application_id=0x504f5250;PRAGMA user_version=9;`)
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
	// Force the 3rd ALTER to fail after the first two changes.
	if _, err = db.Exec("ALTER TABLE workspaces ADD COLUMN viewport_scale REAL"); err != nil {
		t.Fatal(err)
	}
	if err = upgrade(); err == nil {
		t.Fatal("expected transactional migration failure")
	}
	var version, added int
	if err = db.QueryRow("PRAGMA user_version").Scan(&version); err != nil || version != 9 {
		t.Fatal(version, err)
	}
	if err = db.QueryRow("SELECT count(*) FROM pragma_table_info('workspaces') WHERE name IN ('viewport_height','viewport_y')").Scan(&added); err != nil || added != 0 {
		t.Fatal(added, err)
	}
	if _, err = db.Exec("ALTER TABLE workspaces DROP COLUMN viewport_scale"); err != nil {
		t.Fatal(err)
	}
	if err = upgrade(); err != nil {
		t.Fatal(err)
	}
	s := &Store{db: db}
	set, err := s.Workspaces(ctx, "owner", "p")
	if err != nil || set.Selected != "w" || set.Viewport != (core.Viewport{X: 7123, Zoom: 75, Revision: 9}) {
		t.Fatal(set, err)
	}
	stored, err := s.SaveViewport(ctx, "owner", core.ViewportChange{ProjectID: "p", WorkspaceID: "w", WorkspaceRevision: set.Revision, Viewport: core.Viewport{X: 7123, Height: 540, Zoom: .5, Revision: 9}})
	if err != nil || stored.Revision != 10 {
		t.Fatal(stored, err)
	}
	if err = upgrade(); err != nil {
		t.Fatal(err)
	}
	set, err = s.Workspaces(ctx, "owner", "p")
	if err != nil || set.Viewport != stored {
		t.Fatal(set, err)
	}
	if _, err = db.Exec("UPDATE workspaces SET viewport_y=1 WHERE id='w'"); err == nil {
		t.Fatal("fit-height view accepted an illegal Y")
	}
}
