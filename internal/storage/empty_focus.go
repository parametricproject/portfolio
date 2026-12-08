package storage

import (
	"context"
	"database/sql"
)

// Keep foreign keys active throughout the rebuild. Only the tables reached by
// the old parent cascade need staging. Receipt and tombstone history stay in
// place, as do all independently owned sources and their bytes.
func migrateEmptyFocus(ctx context.Context, tx *sql.Tx) error {
	const cols = "id,workspace_id,name,x,y,width,height,position,revision,created_at,modified_at,notifications"
	children := []string{"focus_elements", "element_text", "element_work", "element_references", "structured_children", "work_schedule", "work_occurrences", "work_delivery"}
	if _, err := tx.ExecContext(ctx, "CREATE TEMP TABLE saved_focus AS SELECT "+cols+" FROM focuses"); err != nil {
		return err
	}
	for _, t := range children {
		if _, err := tx.ExecContext(ctx, "CREATE TEMP TABLE saved_"+t+" AS SELECT * FROM "+t); err != nil {
			return err
		}
	}
	var trigger string
	if err := tx.QueryRowContext(ctx, "SELECT sql FROM sqlite_schema WHERE type='trigger' AND name='tombstone_focus'").Scan(&trigger); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DROP TRIGGER tombstone_focus;
 DROP TABLE focuses;
 CREATE TABLE focuses (
 id TEXT PRIMARY KEY NOT NULL, workspace_id TEXT NOT NULL REFERENCES workspaces(id),
 name TEXT NOT NULL, x INTEGER NOT NULL CHECK(x BETWEEN 0 AND 1099511627776),
 y INTEGER NOT NULL CHECK(y>=0),width INTEGER NOT NULL CHECK(width BETWEEN 160 AND 9007199254740991-x),
 height INTEGER NOT NULL CHECK(height BETWEEN 96 AND 1080-y),position INTEGER NOT NULL,
 revision INTEGER NOT NULL DEFAULT 1 CHECK(revision>=1),created_at TEXT NOT NULL,modified_at TEXT NOT NULL,
 notifications INTEGER, UNIQUE(workspace_id,position)) STRICT;
 INSERT INTO focuses SELECT * FROM saved_focus;
 DROP TABLE saved_focus;`); err != nil {
		return err
	}
	for _, t := range children {
		if _, err := tx.ExecContext(ctx, "INSERT INTO "+t+" SELECT * FROM saved_"+t+"; DROP TABLE saved_"+t); err != nil {
			return err
		}
	}
	_, err := tx.ExecContext(ctx, trigger)
	return err
}
