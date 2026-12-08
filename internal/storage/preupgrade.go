package storage

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
)

// Schemas 14 and 17 rebuild populated composition tables. Save a
// consistent SQLite snapshot before the rewrite. Managed bytes are never moved.
func preserveCompositionBeforeUpgrade(ctx context.Context, db *sql.DB, dir string) error {
	var version, app int
	if err := db.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version); err != nil {
		return err
	}
	if version < 11 || version >= profileVersion {
		return nil
	}
	if err := db.QueryRowContext(ctx, "PRAGMA application_id").Scan(&app); err != nil {
		return err
	}
	if app != 0x504f5250 {
		return errors.New("unexpected application database")
	}
	// A profile can contain preferences, Notes or delivery receipts without any
	// Focus or registry rows. Snapshot every supported pre-upgrade profile.
	var bytes int64
	if err := db.QueryRowContext(ctx, "SELECT page_count*page_size FROM pragma_page_count,pragma_page_size").Scan(&bytes); err != nil {
		return err
	}
	if err := spaceFor(dir, bytes); err != nil {
		return err
	}
	backups := filepath.Join(dir, "migration-backups")
	if err := privateDir(backups); err != nil {
		return err
	}
	file, err := os.CreateTemp(backups, ".snapshot-")
	if err != nil {
		return err
	}
	tmp := file.Name()
	defer os.Remove(tmp)
	if err = file.Close(); err != nil {
		return err
	}
	if _, err = db.ExecContext(ctx, "VACUUM INTO ?", tmp); err != nil {
		return err
	}
	file, err = os.Open(tmp)
	if err != nil {
		return err
	}
	if err = errors.Join(file.Sync(), file.Close()); err != nil {
		return err
	}
	if err = os.Link(tmp, filepath.Join(backups, "before-element-composition-"+newID()+".sqlite3")); err != nil {
		return err
	}
	folder, err := os.Open(backups)
	if err != nil {
		return err
	}
	return errors.Join(folder.Sync(), folder.Close())
}
