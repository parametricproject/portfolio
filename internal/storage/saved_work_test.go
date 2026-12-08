// SPDX-License-Identifier: Apache-2.0
package storage

import (
	"context"
	"database/sql"
	"path/filepath"
	"portfolio/internal/core"
	"testing"
)

func TestPreviousWorkRespectsRestoredGeneration(t *testing.T) {
	ctx := context.Background()
	store, profile, err := Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	generation, err := store.Generation(ctx, profile)
	if err != nil {
		t.Fatal(err)
	}
	scope := core.ClientContext{ContextID: "synthetic", ProfileID: profile, Generation: generation}
	if err = store.RegisterWork(ctx, scope, core.DeviceInfo{DeviceLabel: "Office", DeviceDescription: "Firefox on Linux"}, "2026-01-01T00:00:00Z"); err != nil {
		t.Fatal(err)
	}
	location := core.WorkLocation{ProjectID: newID(), ProjectName: "Synthetic name"}
	if err = store.SaveWorkLocation(ctx, scope, core.DeviceInfo{DeviceLabel: "Office", DeviceDescription: "Firefox on Linux"}, "2026-01-02T00:00:00Z", &location); err != nil {
		t.Fatal(err)
	}
	// A restore changes the authoritative generation under the same profile ID.
	next := newID()
	if _, err = store.reg.Exec("UPDATE profile_generations SET generation=? WHERE profile_id=?", next, profile); err != nil {
		t.Fatal(err)
	}
	if err = store.SaveWorkLocation(ctx, scope, core.DeviceInfo{DeviceLabel: "Other"}, "", &location); err != core.ErrConflict {
		t.Fatal(err)
	}
	rows, err := store.SavedWork(ctx)
	if err != nil || len(rows) != 1 || rows[0].WorkLocation != (core.WorkLocation{}) || rows[0].Generation != next {
		t.Fatal(rows, err)
	}
}
func TestR1RegistryMigrationFailureRollsBack(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	s, _, err := Open(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	s.Close()
	db, err := sql.Open("sqlite", filepath.Join(dir, "portfolio", "registry.sqlite3"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	// Leave a collision on the second ALTER in the R1 migration.
	if _, err = db.Exec("ALTER TABLE client_contexts DROP COLUMN generation; PRAGMA user_version=8;"); err != nil {
		t.Fatal(err)
	}
	if got, _, e := OpenExisting(ctx, dir); e == nil {
		got.Close()
		t.Fatal("incompatible registry opened")
	}
	var v, partial int
	if err = db.QueryRow("SELECT user_version,(SELECT count(*) FROM pragma_table_info('client_contexts') WHERE name='generation') FROM pragma_user_version").Scan(&v, &partial); err != nil || v != 8 || partial != 0 {
		t.Fatal(v, partial, err)
	}
}
