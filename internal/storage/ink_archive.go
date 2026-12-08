package storage

import (
	"context"
	"database/sql"
	"encoding/json"

	"portfolio/internal/core"
)

// Check all reachable history states before activating an untrusted archive.
// Each mark contributes two transitions regardless of the number of undo steps.
func validateArchivedInk(ctx context.Context, db *sql.Conn) error {
	var orphan bool
	if err := db.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM workspace_ink i JOIN workspaces w ON w.id=i.workspace_id WHERE w.deleted)").Scan(&orphan); err != nil {
		return err
	}
	if orphan {
		return core.ErrArchive
	}
	rows, err := db.QueryContext(ctx, `SELECT i.workspace_id,i.floor,i.tip,m.id,m.born,m.erased,m.payload
 FROM workspace_marks m JOIN workspace_ink i ON m.workspace_id=i.workspace_id ORDER BY i.workspace_id,m.born`)
	if err != nil {
		return err
	}
	defer rows.Close()
	var workspace string
	type usage struct{ marks, bytes int }
	var delta [65]usage
	withinBudget := func() bool {
		var total usage
		for _, d := range delta {
			total.marks += d.marks
			total.bytes += d.bytes
			if total.marks < 0 || total.marks > maxVisibleMarks || total.bytes < 0 || total.bytes > maxInkBytes {
				return false
			}
		}
		return true
	}
	for rows.Next() {
		var ws, id string
		var floor, tip, born int64
		var erased sql.NullInt64
		var raw []byte
		if err = rows.Scan(&ws, &floor, &tip, &id, &born, &erased, &raw); err != nil {
			return err
		}
		if ws != workspace {
			if !withinBudget() {
				return core.ErrArchive
			}
			workspace = ws
			delta = [65]usage{}
		}
		if !uuid7.MatchString(id) || tip-floor >= int64(len(delta)) || born > tip || erased.Valid && (erased.Int64 <= floor || erased.Int64 > tip) {
			return core.ErrArchive
		}
		var mark core.Annotation
		if json.Unmarshal(raw, &mark) != nil || !core.ValidAnnotation(mark.Rect, &mark.Draw) {
			return core.ErrArchive
		}
		start := max(born-floor, 0)
		delta[start].marks++
		delta[start].bytes += len(raw)
		if erased.Valid {
			end := erased.Int64 - floor
			delta[end].marks--
			delta[end].bytes -= len(raw)
		}
	}
	if !withinBudget() {
		return core.ErrArchive
	}
	return rows.Err()
}
