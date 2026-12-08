package storage

import (
	"context"
	"path/filepath"
	"testing"
)

func TestVisualMigrationRollbackAndRetry(t *testing.T) {
	ctx := context.Background()
	db, err := openDB(filepath.Join(t.TempDir(), "profile.sqlite3"), true)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	id := newID()
	if err = initializeVersion(ctx, db, id, "Preserved", true, 17); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec("INSERT INTO projects(id,profile_id,name,revision,created_at,modified_at) VALUES('p',?,'Prior',3,'a','a');", id); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec("CREATE TABLE media_pending(collision TEXT)"); err != nil {
		t.Fatal(err)
	}
	if initialize(ctx, db, id, "Preserved", false) == nil {
		t.Fatal("failed migration reported success")
	}
	var version, count int
	if err = db.QueryRow("SELECT user_version,(SELECT count(*) FROM element_types) FROM pragma_user_version").Scan(&version, &count); err != nil || version != 17 || count != 5 {
		t.Fatal(version, count, err)
	}
	if _, err = db.Exec("DROP TABLE media_pending"); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err = initialize(ctx, db, id, "Preserved", false); err != nil {
			t.Fatal(err)
		}
	}
	if err = db.QueryRow("SELECT revision,(SELECT count(*) FROM element_types) FROM projects WHERE id='p'").Scan(&version, &count); err != nil || version != 3 || count != 9 {
		t.Fatal(version, count, err)
	}
}
