package storage

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"portfolio/internal/core"
)

// An already-listed empty Project is a supported pre-schema-12 fixture.
func existingProject(ctx context.Context, s *Store, owner, name string) (core.Project, error) {
	p, err := s.CreateProject(ctx, owner, name)
	if err != nil {
		return p, err
	}
	_, err = s.db.ExecContext(ctx, "UPDATE projects SET initiated=0 WHERE id=?", p.ID)
	p.Initiated = false
	return p, err
}
func TestProjectLifecycle(t *testing.T) {
	ctx := context.Background()
	home := t.TempDir()
	s, owner, err := Open(ctx, home)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { s.Close() }()
	m := core.NewMenu(owner, s)
	snapshot := func() core.ProjectSnapshot {
		t.Helper()
		v, err := m.Projects(ctx)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	wantErr := func(got, want error) {
		t.Helper()
		if !errors.Is(got, want) {
			t.Fatalf("got %v, want %v", got, want)
		}
	}
	if v := snapshot(); v.Environment.ProjectID != "" || len(v.Projects) != 0 {
		t.Fatal(v)
	}
	for _, bad := range []string{" ", "a\nb"} {
		_, err = m.CreateProject(ctx, bad)
		wantErr(err, core.ErrProject)
	}
	a, err := existingProject(ctx, s, owner, "Workshop")
	wantErr(err, nil)
	b, err := existingProject(ctx, s, owner, "Workshop")
	wantErr(err, nil)
	records := snapshot().Projects
	if len(records) != 2 || records[0] != a || records[1] != b || a.ID == b.ID || !uuid7.MatchString(a.ID) || a.Name != "Workshop" || a.CreatedAt == "" || a.Revision != 1 {
		t.Fatal(records)
	}
	renamed, err := m.RenameProject(ctx, a.ID, "Bench", a.Revision)
	wantErr(err, nil)
	if renamed.ID != a.ID || renamed.Revision != 2 || renamed.CreatedAt != a.CreatedAt {
		t.Fatal(renamed)
	}
	_, err = m.LaunchProject(ctx, a.ID, a.Revision, 0)
	wantErr(err, core.ErrConflict)
	opened, err := m.LaunchProject(ctx, a.ID, renamed.Revision, 0)
	wantErr(err, nil)
	if snapshot().Environment != opened || opened.ProjectID != renamed.ID {
		t.Fatal(opened)
	}
	_, err = m.LaunchProject(ctx, b.ID, b.Revision, opened.Revision)
	wantErr(err, core.ErrEnvironment)
	wantErr(m.DeleteProject(ctx, a.ID, "Bench", 2), core.ErrEnvironment)
	_, err = m.RenameProject(ctx, a.ID, "Busy", 2)
	wantErr(err, core.ErrEnvironment)
	_, err = m.CreateProject(ctx, "Busy")
	wantErr(err, core.ErrEnvironment)
	_, err = m.Switch(ctx, "anything")
	wantErr(err, core.ErrEnvironment)
	due := int64(1)
	wantErr(m.ChangeReminder(ctx, core.ReminderChange{Action: "create", Title: "Profile reminder", Due: &due}), nil)
	count, err := m.NotifyDue(ctx, time.Now())
	wantErr(err, nil)
	if count != 1 {
		t.Fatal(count)
	}
	_, err = m.ReturnFromProject(ctx, b.ID, opened.Revision, false)
	wantErr(err, core.ErrEnvironment)
	if snapshot().Environment != opened {
		t.Fatal("failed return changed environment")
	}
	closed, err := m.ReturnFromProject(ctx, a.ID, opened.Revision, false)
	wantErr(err, nil)
	reopened, err := m.LaunchProject(ctx, a.ID, 2, closed.Revision)
	wantErr(err, nil)
	_, err = m.ReturnFromProject(ctx, a.ID, opened.Revision, false)
	wantErr(err, core.ErrConflict)
	if snapshot().Environment != reopened {
		t.Fatal("stale tab closed a reopened Project")
	}

	// Core restarts in the System Menu; Project records retain identity.
	wantErr(s.Close(), nil)
	s, owner, err = Open(ctx, home)
	wantErr(err, nil)
	m = core.NewMenu(owner, s)
	if v := snapshot(); v.Environment.ProjectID != "" || len(v.Projects) != 2 || v.Projects[0] != renamed {
		t.Fatal(v)
	}
	other, err := m.Create(ctx, "Other")
	wantErr(err, nil)
	_, err = m.Switch(ctx, other.ID)
	wantErr(err, nil)
	if len(snapshot().Projects) != 0 {
		t.Fatal("discovery crossed profiles")
	}
	_, err = m.LaunchProject(ctx, a.ID, 2, snapshot().Environment.Revision)
	wantErr(err, core.ErrProjectMissing)
	_, err = m.RenameProject(ctx, a.ID, "foreign", 2)
	wantErr(err, core.ErrProjectMissing)
	wantErr(m.DeleteProject(ctx, a.ID, "Bench", 2), core.ErrProjectMissing)
	_, err = m.Switch(ctx, owner)
	wantErr(err, nil)

	wantErr(m.DeleteProject(ctx, a.ID, "Workshop", 2), core.ErrProject)
	wantErr(m.DeleteProject(ctx, a.ID, "Bench", 1), core.ErrConflict)
	path := filepath.Join(home, "portfolio", "profiles", owner, "managed", "existing-file")
	if err = os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(path, []byte("preserve"), 0600); err != nil {
		t.Fatal(err)
	}
	wantErr(m.DeleteProject(ctx, a.ID, "Bench", 2), nil)
	if v := snapshot(); len(v.Projects) != 1 || v.Projects[0] != b {
		t.Fatal(v)
	}
	_, err = m.LaunchProject(ctx, a.ID, 2, snapshot().Environment.Revision)
	wantErr(err, core.ErrProjectMissing)
	wantErr(m.DeleteProject(ctx, a.ID, "Bench", 2), core.ErrProjectMissing)
	var tombstones int
	wantErr(s.db.QueryRow("SELECT count(*) FROM projects WHERE id=? AND name='' AND deleted=1 AND revision=3", a.ID).Scan(&tombstones), nil)
	if tombstones != 1 {
		t.Fatal(tombstones)
	}
	data, err := os.ReadFile(path)
	if err != nil || string(data) != "preserve" {
		t.Fatal(err, string(data))
	}
	reminders, err := m.Reminders(ctx)
	if err != nil || len(reminders) != 1 {
		t.Fatal(reminders, err)
	}
}

func TestVersionFiveProjectMigration(t *testing.T) {
	ctx := context.Background()
	db, err := openDB(filepath.Join(t.TempDir(), "previous.sqlite3"), true)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	_, err = db.Exec(profileSchema + profileUpgrade + directoryUpgrade + notesReminderUpgrade + `
 ALTER TABLE directory_entries ADD COLUMN original_title TEXT NOT NULL DEFAULT '';
 INSERT INTO profile VALUES(1,'p','Owner',3,'created','modified');
 INSERT INTO directory_versions VALUES('p','notes',2);
 INSERT INTO directory_entries(id,profile_id,tree,parent,kind,label,body,position,created_at,modified_at,revision,original_title)
 VALUES('legacy','p','notes',NULL,'text','Saved','Body.',0,'created','modified',2,'Original title');
 PRAGMA application_id=0x504f5250; PRAGMA user_version=5;`)
	if err != nil {
		t.Fatal(err)
	}
	upgrade := func() error {
		tx, err := db.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		defer tx.Rollback()
		if err = migrate(ctx, tx, 0x504f5250, profileSchema, false); err != nil {
			return err
		}
		return tx.Commit()
	}
	// A collision after CREATE TABLE must roll the entire migration back.
	if _, err = db.Exec("CREATE INDEX projects_discovery ON profile(name)"); err != nil {
		t.Fatal(err)
	}
	if err = upgrade(); err == nil {
		t.Fatal("expected migration failure")
	}
	var version, tables int
	if err = db.QueryRow("PRAGMA user_version").Scan(&version); err != nil || version != 5 {
		t.Fatal(version, err)
	}
	if err = db.QueryRow("SELECT count(*) FROM sqlite_schema WHERE name='projects'").Scan(&tables); err != nil || tables != 0 {
		t.Fatal(tables, err)
	}
	if _, err = db.Exec("DROP INDEX projects_discovery"); err != nil {
		t.Fatal(err)
	}
	if err = upgrade(); err != nil {
		t.Fatal(err)
	}
	if err = upgrade(); err != nil {
		t.Fatal(err)
	}
	m := core.NewMenu("p", &Store{db: db})
	notes, err := m.Directory(ctx, "notes")
	if err != nil || notes.Revision != 2 || len(notes.Entries) != 1 || notes.Entries[0].OriginalTitle != "Original title" || notes.Entries[0].Body != "Body." {
		t.Fatal(notes, err)
	}
	snap, err := m.Projects(ctx)
	if err != nil || len(snap.Projects) != 0 {
		t.Fatal(snap, err)
	}
}
