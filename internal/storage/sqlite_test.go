package storage

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"portfolio/internal/core"
)

func TestRestartAndPragmas(t *testing.T) {
	ctx := context.Background()
	home := t.TempDir()
	store, id, err := Open(ctx, home)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	if !uuid7.MatchString(id) {
		t.Fatal("UUIDv7")
	}
	for k, want := range map[string]string{"user_version": "26", "journal_mode": "wal", "foreign_keys": "1", "synchronous": "2", "busy_timeout": "3000"} {
		var got string
		if err := store.db.QueryRow("PRAGMA " + k).Scan(&got); err != nil || got != want {
			t.Fatal(k, got, err)
		}
	}
	p, err := store.Rename(ctx, id, "Updated", 1)
	if err != nil || p.Revision != 2 {
		t.Fatal(p, err)
	}
	if _, err := store.Read(ctx, newID()); !errors.Is(err, core.ErrOwnership) {
		t.Fatal(err)
	}
	if _, err := store.Rename(ctx, id, "Stale", 1); !errors.Is(err, core.ErrConflict) {
		t.Fatal(err)
	}
	if err = store.Close(); err != nil {
		t.Fatal(err)
	}
	next, nextID, err := Open(ctx, home)
	if err != nil {
		t.Fatal(err)
	}
	defer next.Close()
	persisted, err := next.Read(ctx, id)
	if err != nil || id != nextID || persisted != p {
		t.Fatal(persisted, err)
	}
	for _, file := range []string{"registry.sqlite3", filepath.Join("profiles", id, "profile.sqlite3")} {
		info, err := os.Stat(filepath.Join(home, "portfolio", file))
		if err != nil || info.Mode().Perm() != 0600 {
			t.Fatal(file, err)
		}
	}
}
func TestInstallationLock(t *testing.T) {
	ctx := context.Background()
	home := t.TempDir()
	first, id, err := Open(ctx, home)
	if err != nil {
		t.Fatal(err)
	}
	if second, _, err := Open(ctx, home); err == nil {
		second.Close()
		t.Fatal("second writer admitted")
	}
	if err = first.Close(); err != nil {
		t.Fatal(err)
	}
	second, again, err := Open(ctx, home)
	if err != nil {
		t.Fatal(err)
	}
	defer second.Close()
	if again != id {
		t.Fatal("identity changed")
	}
}
func TestRecovery(t *testing.T) {
	ctx := context.Background()
	home := t.TempDir()
	s, id, err := Open(ctx, home)
	if err != nil {
		t.Fatal(err)
	}
	s.Close()
	file := filepath.Join(home, "portfolio", "profiles", id, "profile.sqlite3")
	if err = os.Remove(file); err != nil {
		t.Fatal(err)
	}
	if s, _, err = Open(ctx, home); err == nil {
		s.Close()
		t.Fatal("missing ready profile recreated")
	}
	reg, err := openDB(filepath.Join(home, "portfolio", "registry.sqlite3"), false)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = reg.Exec("UPDATE profiles SET state='initializing' WHERE id=?", id); err != nil {
		t.Fatal(err)
	}
	reg.Close()
	s, recovered, err := Open(ctx, home)
	if err != nil || recovered != id {
		t.Fatal(recovered, err)
	}
	if _, err = s.db.Exec("PRAGMA user_version=99"); err != nil {
		t.Fatal(err)
	}
	s.Close()
	if s, _, err = Open(ctx, home); err == nil {
		s.Close()
		t.Fatal("future version accepted")
	}
	db, err := openDB(file, false)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var version int
	if err = db.QueryRow("PRAGMA user_version").Scan(&version); err != nil || version != 99 {
		t.Fatal(version, err)
	}
}
func TestSymlinkAndPrivateDirectories(t *testing.T) {
	ctx := context.Background()
	home := t.TempDir()
	outside := t.TempDir()
	if err := os.Symlink(outside, filepath.Join(home, "portfolio")); err != nil {
		t.Fatal(err)
	}
	if s, _, err := Open(ctx, home); err == nil {
		s.Close()
		t.Fatal("followed directory symlink")
	}
	entries, err := os.ReadDir(outside)
	if err != nil || len(entries) != 0 {
		t.Fatal(entries, err)
	}
	for _, suffix := range []string{"", "-wal", "-shm", "-journal"} {
		root := t.TempDir()
		file := filepath.Join(root, "registry.sqlite3")
		if err = os.Symlink(filepath.Join(outside, "missing"), file+suffix); err != nil {
			t.Fatal(err)
		}
		if db, err := openDB(file, true); err == nil {
			db.Close()
			t.Fatal("followed symlink", suffix)
		}
	}
}
