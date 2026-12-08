package storage

import (
	"context"
	"database/sql"
	"errors"
	"portfolio/internal/core"
)

func (s *Store) CopyFile(ctx context.Context, owner string, q core.CopyRequest) (core.NativeSource, error) {
	f, item, err := s.OpenMedia(ctx, owner, q.ID)
	if err != nil {
		return core.NativeSource{}, err
	}
	defer f.Close()
	if item.Revision != q.Revision {
		return core.NativeSource{}, core.ErrConflict
	}
	return s.importMedia(ctx, owner, q.Name, q.ParentID, f, &item)
}

const linkSelect = `SELECT l.id,l.revision,l.context,l.owner_id,l.target_id,l.label,t.kind,t.deleted,'','',''
 FROM context_links l JOIN native_sources t ON t.id=l.target_id`

func readLinks(ctx context.Context, tx *sql.Tx, query string, args []any, limit int) (core.LinkPage, error) {
	out := core.LinkPage{Items: []core.ContextLink{}}
	rows, err := tx.QueryContext(ctx, query, args...)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		if len(out.Items) == limit {
			out.More = true
			break
		}
		var l core.ContextLink
		if err := rows.Scan(&l.ID, &l.Revision, &l.Context, &l.OwnerID, &l.TargetID, &l.Label, &l.TargetKind, &l.Missing, &l.ProjectID, &l.WorkspaceID, &l.FocusID); err != nil {
			return out, err
		}
		out.Items = append(out.Items, l)
	}
	return out, rows.Err()
}
func (s *Store) Links(ctx context.Context, owner string, q core.LinkRequest) (core.LinkPage, error) {
	var empty core.LinkPage
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return empty, err
	}
	defer tx.Rollback()
	if err = verifyOwner(ctx, tx, owner); err != nil {
		return empty, err
	}
	if q.Action == "inspect" {
		return readLinks(ctx, tx, `WITH used(element_id) AS (
            SELECT element_id FROM element_references WHERE source_id=?1
            UNION SELECT sheet FROM sheet_dependencies WHERE target=?1 OR json_extract(binding,'$.entityId')=?1
            UNION SELECT w.id FROM element_work w JOIN focus_elements e ON e.id=w.id
              JOIN json_each(w.payload,'$.series') series
              JOIN json_each(series.value) axis ON axis.key IN ('entities','xEntities')
              JOIN json_each(axis.value) v
              WHERE e.type='wb02.chart' AND (json_extract(v.value,'$.entityId')=?1 OR json_extract(v.value,'$.attributeId')=?1)
            UNION SELECT w.id FROM element_work w JOIN focus_elements e ON e.id=w.id
              JOIN json_each(w.payload,'$.series') series WHERE e.type='wb02.chart'
              AND (json_extract(series.value,'$.source.entityId')=?1 OR json_extract(series.value,'$.source.attributeId')=?1)
        ) `+linkSelect+` WHERE target_id=?1
        UNION ALL SELECT e.id,e.content_revision,'project',e.id,t.id,e.type,t.kind,t.deleted,p.id,w.id,f.id
        FROM used JOIN native_sources t ON t.id=?1 JOIN focus_elements e ON e.id=used.element_id
        JOIN focuses f ON f.id=e.focus_id JOIN workspaces w ON w.id=f.workspace_id JOIN projects p ON p.id=w.project_id
        WHERE p.deleted=0 AND w.deleted=0 ORDER BY 3,1 LIMIT ?2 OFFSET ?3`, []any{q.TargetID, q.Limit + 1, q.Offset}, q.Limit)
	}
	if q.Action == "delete" || q.Action == "update" {
		var rev int64
		err := tx.QueryRowContext(ctx, "SELECT context,owner_id,revision FROM context_links WHERE id=?", q.ID).Scan(&q.Context, &q.OwnerID, &rev)
		if errors.Is(err, sql.ErrNoRows) {
			return empty, core.ErrSourceMissing
		}
		if err != nil {
			return empty, err
		}
		if rev != q.Revision {
			return empty, core.ErrConflict
		}
	}
	if q.Context != "overlay" {
		var exists bool
		query := "SELECT EXISTS(SELECT 1 FROM directory_entries WHERE profile_id=? AND id=? AND tree=? AND deleted=0)"
		args := []any{owner, q.OwnerID, q.Context}
		if q.Context == "reminders" {
			query = "SELECT EXISTS(SELECT 1 FROM reminders WHERE profile_id=? AND id=? AND deleted=0)"
			args = args[:2]
		}
		if err := tx.QueryRowContext(ctx, query, args...).Scan(&exists); err != nil {
			return empty, err
		}
		if !exists {
			return empty, core.ErrSourceMissing
		}
	}
	if q.Action == "list" {
		return readLinks(ctx, tx, linkSelect+" WHERE context=? AND owner_id=? ORDER BY l.id LIMIT ? OFFSET ?", []any{q.Context, q.OwnerID, q.Limit + 1, q.Offset}, q.Limit)
	}
	if q.Action == "delete" {
		_, err = tx.ExecContext(ctx, "DELETE FROM context_links WHERE id=?", q.ID)
	} else {
		target, err := source(ctx, tx, q.TargetID)
		if err != nil {
			return empty, err
		}
		switch target.Kind {
		case "entity":
			if q.Context == "overlay" {
				return empty, core.ErrInvalid
			}
		case "folder", "file":
			if q.Context == "notes" || q.Context == "reminders" {
				return empty, core.ErrInvalid
			}
		default:
			return empty, core.ErrInvalid
		}
		var duplicate bool
		if err := tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM context_links WHERE context=? AND owner_id=? AND target_id=? AND id<>?)", q.Context, q.OwnerID, q.TargetID, q.ID).Scan(&duplicate); err != nil {
			return empty, err
		}
		if duplicate {
			return empty, core.ErrConflict
		}
		if q.Action == "create" {
			q.ID = newID()
			_, err = tx.ExecContext(ctx, "INSERT INTO context_links VALUES(?,?,?,?,?,1)", q.ID, q.Context, q.OwnerID, q.TargetID, q.Label)
		} else {
			_, err = tx.ExecContext(ctx, "UPDATE context_links SET target_id=?,label=?,revision=revision+1 WHERE id=?", q.TargetID, q.Label, q.ID)
		}
		if err != nil {
			return empty, err
		}
	}
	if err != nil {
		return empty, err
	}
	out, err := readLinks(ctx, tx, linkSelect+" WHERE l.id=?", []any{q.ID}, 1)
	if err != nil {
		return empty, err
	}
	return out, tx.Commit()
}
