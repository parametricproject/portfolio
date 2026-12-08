package storage

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"portfolio/internal/core"
)

func TestVersionOneUpgrade(t *testing.T) {
	ctx := context.Background()
	home := t.TempDir()
	id := newID()
	root := filepath.Join(home, "portfolio")
	dir := filepath.Join(root, "profiles", id)
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	for _, f := range []struct{ path, schema, setup string }{
		{filepath.Join(root, "registry.sqlite3"), registrySchema, "PRAGMA application_id=0x504f5252; INSERT INTO profiles VALUES(?,'ready',1)"},
		{filepath.Join(dir, "profile.sqlite3"), profileSchema, "PRAGMA application_id=0x504f5250; INSERT INTO profile VALUES(1,?,'Existing',7,'t','t')"},
	} {
		db, err := openDB(f.path, true)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = db.Exec(f.schema + "PRAGMA user_version=1;"); err != nil {
			t.Fatal(err)
		}
		if _, err = db.Exec(f.setup, id); err != nil {
			t.Fatal(err)
		}
		db.Close()
	}
	s, active, err := Open(ctx, home)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	p, err := s.Read(ctx, id)
	if err != nil || active != id || p.Name != "Existing" || p.Revision != 7 {
		t.Fatal(p, err)
	}
	prefs, err := s.Preferences(ctx, id)
	if err != nil || !prefs.ShowOverlayHints || prefs.Revision != 0 {
		t.Fatal(prefs, err)
	}
}
func TestRecoverProfileChanges(t *testing.T) {
	ctx := context.Background()
	home := t.TempDir()
	s, active, err := Open(ctx, home)
	if err != nil {
		t.Fatal(err)
	}
	id := newID()
	if _, err = s.reg.Exec("INSERT INTO profile_changes VALUES(?,'create','Recovered','t')", id); err != nil {
		t.Fatal(err)
	}
	// Files are durable, but registry finalization was interrupted.
	db, err := s.profileDB(ctx, id, "Recovered", true)
	if err != nil {
		t.Fatal(err)
	}
	db.Close()
	s.Close()
	s, _, err = Open(ctx, home)
	if err != nil {
		t.Fatal(err)
	}
	items, err := s.List(ctx)
	if err != nil || len(items) != 2 || items[1].ID != id || items[1].Name != "Recovered" {
		t.Fatal(items, err)
	}
	if _, err = s.reg.Exec("INSERT INTO profile_changes VALUES(?,'delete','','t'); DELETE FROM profiles WHERE id=?", id, id); err != nil {
		t.Fatal(err)
	}
	s.Close()
	s, again, err := Open(ctx, home)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if again != active {
		t.Fatal("active profile changed")
	}
	if _, err = os.Lstat(filepath.Join(s.root, id)); !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
	var op, name string
	if err = s.reg.QueryRow("SELECT operation,name FROM profile_changes WHERE id=?", id).Scan(&op, &name); err != nil || op != "deleted" || name != "" {
		t.Fatal(op, name, err)
	}
	if _, err = s.Read(ctx, id); !errors.Is(err, core.ErrOwnership) {
		t.Fatal(err)
	}
}

func TestInactiveProfileFileSafety(t *testing.T) {
	ctx := context.Background()
	s, id, err := Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	p, err := s.Create(ctx, "Disposable")
	if err != nil {
		t.Fatal(err)
	}
	sentinel := filepath.Join(t.TempDir(), "external")
	if err = os.WriteFile(sentinel, []byte("untouched"), 0600); err != nil {
		t.Fatal(err)
	}
	if err = os.Symlink(sentinel, filepath.Join(s.root, p.ID, "shortcut")); err != nil {
		t.Fatal(err)
	}
	if err = s.Delete(ctx, id, "Personal", 1); !errors.Is(err, core.ErrInvalid) {
		t.Fatal(err)
	}
	if err = s.Delete(ctx, p.ID, p.Name, p.Revision); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(sentinel); err != nil || string(data) != "untouched" {
		t.Fatal("external target changed", err)
	}
	p, err = s.Create(ctx, "Unavailable")
	if err != nil {
		t.Fatal(err)
	}
	if err = os.Remove(filepath.Join(s.root, p.ID, "profile.sqlite3")); err != nil {
		t.Fatal(err)
	}
	list, err := s.List(ctx)
	if err != nil || len(list) != 2 || list[1].Revision != 0 {
		t.Fatal(list, err)
	}
	if _, err = s.Switch(ctx, p.ID); err == nil {
		t.Fatal("missing database recreated")
	}
	if current, err := s.Read(ctx, id); err != nil || current.Name != "Personal" {
		t.Fatal(current, err)
	}
}
