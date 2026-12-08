package storage

import (
	"context"
	"errors"
	"path/filepath"
	"reflect"
	"testing"

	"portfolio/internal/core"
)

func TestWorkspaceLifecycle(t *testing.T) {
	ctx := context.Background()
	home := t.TempDir()
	s, owner, err := Open(ctx, home)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { s.Close() }()
	menu := core.NewMenu(owner, s)
	create := func(name string) core.Project {
		t.Helper()
		active, _ := menu.Profile(ctx)
		p, e := existingProject(ctx, s, active.ID, name)
		if e != nil {
			t.Fatal(e)
		}
		return p
	}
	snapshot := func() core.ProjectSnapshot {
		t.Helper()
		s, e := menu.Projects(ctx)
		if e != nil {
			t.Fatal(e)
		}
		return s
	}
	launch := func(p core.Project) {
		t.Helper()
		if _, err := menu.LaunchProject(ctx, p.ID, p.Revision, snapshot().Environment.Revision); err != nil {
			t.Fatal(err)
		}
	}
	leave := func() {
		t.Helper()
		s := snapshot()
		if _, err := menu.ReturnFromProject(ctx, s.Environment.ProjectID, s.Environment.Revision, false); err != nil {
			t.Fatal(err)
		}
	}
	mutate := func(in core.WorkspaceChange, want error) core.WorkspaceSet {
		t.Helper()
		before := snapshot()
		in.EnvironmentRevision = &before.Environment.Revision
		in.ProjectID = before.Environment.ProjectID
		if in.Revision == 0 {
			in.Revision = before.Workspaces.Revision
		}
		set, err := menu.ChangeWorkspace(ctx, in)
		if !errors.Is(err, want) {
			t.Fatalf("%s: got %v, want %v", in.Action, err, want)
		}
		if want != nil && !reflect.DeepEqual(before, snapshot()) {
			t.Fatal("failed command changed state")
		}
		return set
	}
	p := create("First")
	other := create("Second")
	launch(p)
	initial := snapshot().Workspaces
	if len(initial.Entries) != 1 || initial.Entries[0].Name != "Workspace 1" || initial.Selected != initial.Entries[0].ID || !uuid7.MatchString(initial.Selected) {
		t.Fatal(initial)
	}
	first := initial.Selected
	mutate(core.WorkspaceChange{Action: "delete", ID: first, Confirmation: "Workspace 1"}, core.ErrLastWorkspace)
	added := mutate(core.WorkspaceChange{Action: "create", Name: "Other"}, nil)
	second := added.Selected
	if second == first || !uuid7.MatchString(second) {
		t.Fatal(added)
	}
	mutate(core.WorkspaceChange{Action: "select", ID: first, Revision: initial.Revision}, core.ErrConflict)
	renamed := mutate(core.WorkspaceChange{Action: "rename", ID: first, Name: "Plan"}, nil)
	if renamed.Entries[0] != (core.Workspace{ID: first, Name: "Plan"}) {
		t.Fatal(renamed)
	}
	moved := mutate(core.WorkspaceChange{Action: "move", ID: second, Step: -1}, nil)
	if moved.Selected != second || moved.Entries[0].ID != second || moved.Entries[1].ID != first {
		t.Fatal(moved)
	}
	mutate(core.WorkspaceChange{Action: "move", ID: second, Step: -1}, core.ErrWorkspace)
	saved := mutate(core.WorkspaceChange{Action: "select", ID: first}, nil)
	oldEnv := snapshot().Environment
	leave()
	launch(other)
	otherSet := snapshot().Workspaces
	if otherSet.Selected == first || len(otherSet.Entries) != 1 {
		t.Fatal(otherSet)
	}
	mutate(core.WorkspaceChange{Action: "select", ID: first}, core.ErrWorkspace)
	if _, err := menu.ChangeWorkspace(ctx, core.WorkspaceChange{Action: "create", Name: "Wrong project", Revision: 1, ProjectID: p.ID, EnvironmentRevision: &oldEnv.Revision}); !errors.Is(err, core.ErrEnvironment) {
		t.Fatal(err)
	}
	leave()
	if err = s.Close(); err != nil {
		t.Fatal(err)
	}
	s, owner, err = Open(ctx, home)
	if err != nil {
		t.Fatal(err)
	}
	menu = core.NewMenu(owner, s)
	launch(p)
	if !reflect.DeepEqual(*snapshot().Workspaces, saved) {
		t.Fatal("lost selection or order on restart")
	}
	if _, err = menu.ChangeWorkspace(ctx, core.WorkspaceChange{Action: "create", Name: "Stale", Revision: saved.Revision, ProjectID: p.ID, EnvironmentRevision: new(int64)}); !errors.Is(err, core.ErrEnvironment) {
		t.Fatal(err)
	}
	mutate(core.WorkspaceChange{Action: "delete", ID: first, Confirmation: "Wrong"}, core.ErrWorkspace)
	remaining := mutate(core.WorkspaceChange{Action: "delete", ID: first, Confirmation: "Plan"}, nil)
	if remaining.Selected != second || len(remaining.Entries) != 1 {
		t.Fatal(remaining)
	}
	leave()
	profile, err := menu.Create(ctx, "Other profile")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = menu.Switch(ctx, profile.ID); err != nil {
		t.Fatal(err)
	}
	own := create("First")
	launch(own)
	mutate(core.WorkspaceChange{Action: "select", ID: second}, core.ErrWorkspace)
	leave()
	if _, err = menu.Switch(ctx, owner); err != nil {
		t.Fatal(err)
	}
	if err = menu.DeleteProject(ctx, p.ID, p.Name, p.Revision); err != nil {
		t.Fatal(err)
	}
	var live int
	if err = s.db.QueryRow("SELECT count(*) FROM workspaces WHERE project_id=? AND (deleted=0 OR name!='')", p.ID).Scan(&live); err != nil || live != 0 {
		t.Fatal(live, err)
	}
	launch(other)
	if !reflect.DeepEqual(snapshot().Workspaces, otherSet) {
		t.Fatal("sibling Project changed")
	}
}

func TestWorkspaceMigrationRollbackAndRetry(t *testing.T) {
	ctx := context.Background()
	db, err := openDB(filepath.Join(t.TempDir(), "previous.sqlite3"), true)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	_, err = db.Exec(profileSchema + profileUpgrade + directoryUpgrade + notesReminderUpgrade + projectUpgrade + `
 ALTER TABLE directory_entries ADD COLUMN original_title TEXT NOT NULL DEFAULT '';
 INSERT INTO profile VALUES(1,'owner','Owner',1,'created','modified');
 INSERT INTO projects VALUES('a','owner','First',4,'created','modified',0),('b','owner','Second',2,'created','modified',0),('c','owner','',3,'created','modified',1);
 PRAGMA application_id=0x504f5250; PRAGMA user_version=6;
 CREATE TRIGGER block_backfill BEFORE UPDATE ON projects WHEN NEW.id='b' BEGIN SELECT RAISE(ABORT,'test interruption');END;`)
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
		t.Fatal("expected interrupted backfill")
	}
	var v, n int
	if err = db.QueryRow("PRAGMA user_version").Scan(&v); err != nil || v != 6 {
		t.Fatal(v, err)
	}
	if err = db.QueryRow("SELECT count(*) FROM sqlite_schema WHERE name IN ('workspaces','clear_quick_note_destination')").Scan(&n); err != nil || n != 0 {
		t.Fatal(n, err)
	}
	if _, err = db.Exec("DROP TRIGGER block_backfill"); err != nil {
		t.Fatal(err)
	}
	if err = upgrade(); err != nil {
		t.Fatal(err)
	}
	s := &Store{db: db}
	initial, err := s.Workspaces(ctx, "owner", "a")
	if err != nil {
		t.Fatal(err)
	}
	if err = upgrade(); err != nil {
		t.Fatal(err)
	}
	after, err := s.Workspaces(ctx, "owner", "a")
	if err != nil || !reflect.DeepEqual(initial, after) || len(after.Entries) != 1 || !uuid7.MatchString(after.Selected) {
		t.Fatal(after, err)
	}
	if err = db.QueryRow("SELECT count(*) FROM workspaces").Scan(&n); err != nil || n != 2 {
		t.Fatal(n, err)
	}
	p, err := s.ReadProject(ctx, "owner", "a")
	if err != nil || p != (core.Project{ID: "a", Name: "First", Revision: 4, CreatedAt: "created", ModifiedAt: "modified"}) {
		t.Fatal(p, err)
	}
	if _, err = db.Exec("CREATE TRIGGER block_initial BEFORE INSERT ON workspaces BEGIN SELECT RAISE(ABORT,'test create');END"); err != nil {
		t.Fatal(err)
	}
	if _, err = s.CreateProject(ctx, "owner", "Incomplete"); err == nil {
		t.Fatal("expected create failure")
	}
	if err = db.QueryRow("SELECT count(*) FROM projects").Scan(&n); err != nil || n != 3 {
		t.Fatal(n, err)
	}
}
