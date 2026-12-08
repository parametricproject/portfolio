package storage

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"portfolio/internal/core"
	"strings"
	"testing"
)

// Historical migration tests start with a populated isolated installation and
// explicitly reconstruct the prior schema, including its cyclic ownership keys.
func restoreSchema13(t *testing.T, db *sql.DB) {
	t.Helper()
	_, table, _ := strings.Cut(focusUpgrade, "CREATE TABLE focus_elements")
	table, _, _ = strings.Cut(table, "CREATE TABLE genesis_receipts")
	_, trigger, _ := strings.Cut(focusUpgrade, "CREATE TRIGGER tombstone_focus")
	trigger, _, _ = strings.Cut(trigger, "CREATE TRIGGER delete_workspace_composition")
	tx, err := db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	_, err = tx.Exec(dropWorkspaceInkForLegacyFixture + `ALTER TABLE reminders DROP COLUMN date_only; DROP TABLE work_delivery;DROP TABLE work_schedule;DROP TABLE work_occurrences;DROP TABLE media_pending;DROP TABLE profile_delivery;DROP TABLE structured_children;DROP TABLE element_work;
 ALTER TABLE preferences DROP COLUMN notification_time;ALTER TABLE directory_entries DROP COLUMN milestone_id;
 ALTER TABLE projects DROP COLUMN notification_revision;ALTER TABLE projects DROP COLUMN notifications;ALTER TABLE focuses DROP COLUMN notifications;
 CREATE TEMP TABLE legacy_focus AS SELECT * FROM focuses;
 CREATE TEMP TABLE legacy_element AS SELECT e.id,e.focus_id,e.type,e.x,e.y,e.width,e.height,e.position,t.body,e.content_revision FROM focus_elements e JOIN element_text t ON t.id=e.id;
 DROP TRIGGER tombstone_focus;
 DELETE FROM focuses;
 DROP TABLE element_references;DROP TABLE element_text;DROP TABLE focus_elements;DROP TABLE element_types;DROP TABLE source_file_jobs;DROP TABLE native_sources;
 CREATE TABLE focus_elements` + table + `
 INSERT INTO focuses SELECT * FROM legacy_focus;
 INSERT INTO focus_elements SELECT * FROM legacy_element;
 DROP TABLE legacy_focus; DROP TABLE legacy_element; CREATE TRIGGER tombstone_focus` + trigger + `PRAGMA user_version=13`)
	if err != nil {
		t.Fatal(err)
	}
	if err = tx.Commit(); err != nil {
		t.Fatal(err)
	}
}

func TestElementMigrationRollsBackAndRetries(t *testing.T) {
	ctx := context.Background()
	store, owner, err := Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	m := core.NewMenu(owner, store)
	p, err := m.CreateProject(ctx, "Migrating")
	if err != nil {
		t.Fatal(err)
	}
	snap, err := m.Projects(ctx)
	if err != nil {
		t.Fatal(err)
	}
	scope := core.FocusScope{ProjectID: p.ID, WorkspaceID: snap.Workspaces.Selected, EnvironmentRevision: snap.Environment.Revision, WorkspaceRevision: snap.Workspaces.Revision}
	receipt, err := m.CreateFocus(ctx, scope, core.FocusCreation{Revision: 1, RequestID: testRequestID, Body: "literal <b>\n 雪"})
	if err != nil {
		t.Fatal(err)
	}
	before, err := m.FocusDetail(ctx, scope, receipt.FocusID)
	if err != nil {
		t.Fatal(err)
	}
	restoreSchema13(t, store.db)
	dir := filepath.Join(store.root, owner)
	if err = preserveCompositionBeforeUpgrade(ctx, store.db, dir); err != nil {
		t.Fatal(err)
	}
	files, err := filepath.Glob(filepath.Join(dir, "migration-backups", "*.sqlite3"))
	if err != nil || len(files) != 1 {
		t.Fatal(files, err)
	}
	stat, err := os.Stat(files[0])
	if err != nil || stat.Mode().Perm() != 0600 {
		t.Fatal(stat, err)
	}
	backup, err := sql.Open("sqlite", files[0])
	if err != nil {
		t.Fatal(err)
	}
	var preserved string
	err = backup.QueryRow("SELECT body FROM focus_elements WHERE id=?", receipt.ElementID).Scan(&preserved)
	backup.Close()
	if err != nil || preserved != before.Elements[0].Body {
		t.Fatal("pre-upgrade snapshot", preserved, err)
	}

	if _, err = store.db.Exec("CREATE TABLE native_sources(collision INT)"); err != nil {
		t.Fatal(err)
	}
	if err = initialize(ctx, store.db, owner, "", false); err == nil {
		t.Fatal("expected failed migration")
	}
	var version int
	var body string
	if err = store.db.QueryRow("PRAGMA user_version").Scan(&version); err != nil || version != 13 {
		t.Fatal(version, err)
	}
	if err = store.db.QueryRow("SELECT body FROM focus_elements WHERE id=?", receipt.ElementID).Scan(&body); err != nil || body != before.Elements[0].Body {
		t.Fatal(body, err)
	}
	if _, err = store.db.Exec("DROP TABLE native_sources"); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if err = initialize(ctx, store.db, owner, "", false); err != nil {
			t.Fatal(err)
		}
	}
	after, err := m.FocusDetail(ctx, scope, receipt.FocusID)
	if err != nil || after.Focus != before.Focus || after.Elements[0] != before.Elements[0] || after.Revision != before.Revision {
		t.Fatal(after, err)
	}
}
