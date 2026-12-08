package storage

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"portfolio/internal/core"
)

func (s *Store) Directory(ctx context.Context, owner, tree string) (core.DirectoryTree, error) {
	result := core.DirectoryTree{Entries: []core.DirectoryEntry{}}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return result, err
	}
	defer tx.Rollback()
	err = tx.QueryRowContext(ctx, "SELECT coalesce(v.revision,0),coalesce(v.quick_note_destination,'') FROM profile p LEFT JOIN directory_versions v ON v.profile_id=p.id AND v.tree=? WHERE p.id=?", tree, owner).Scan(&result.Revision, &result.QuickNoteDestination)
	if errors.Is(err, sql.ErrNoRows) {
		return result, core.ErrOwnership
	}
	if err != nil {
		return result, err
	}
	rows, err := tx.QueryContext(ctx, "SELECT id,coalesce(parent,''),CASE WHEN milestone_id IS NOT NULL THEN 'milestone' ELSE kind END,label,coalesce(milestone_id,body),created_at,modified_at,original_title FROM directory_entries WHERE profile_id=? AND tree=? AND deleted=0 ORDER BY parent,position,id", owner, tree)
	if err != nil {
		return result, err
	}
	defer rows.Close()
	for rows.Next() {
		var e core.DirectoryEntry
		if err = rows.Scan(&e.ID, &e.Parent, &e.Kind, &e.Label, &e.Body, &e.CreatedAt, &e.ModifiedAt, &e.OriginalTitle); err != nil {
			return result, err
		}
		result.Entries = append(result.Entries, e)
	}
	return result, rows.Err()
}

func (s *Store) ChangeDirectory(ctx context.Context, owner, tree string, in core.DirectoryChange) (string, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return "", err
	}
	defer tx.Rollback()
	_, err = tx.ExecContext(ctx, "INSERT INTO directory_versions(profile_id,tree,revision) SELECT id,?,0 FROM profile WHERE id=? ON CONFLICT DO NOTHING", tree, owner)
	if err != nil {
		return "", err
	}
	res, err := tx.ExecContext(ctx, "UPDATE directory_versions SET revision=revision+1 WHERE profile_id=? AND tree=? AND revision=?", owner, tree, *in.Revision)
	if err != nil {
		return "", err
	}
	if n, _ := res.RowsAffected(); n != 1 {
		return "", core.ErrConflict
	}
	now := time.Now().UTC().Format(time.RFC3339Nano)
	revision := *in.Revision + 1
	if in.Action != "create" && (in.Action != "setQuickNoteDestination" || in.ID != "") {
		var kind string
		err = tx.QueryRowContext(ctx, "SELECT CASE WHEN milestone_id IS NOT NULL THEN 'milestone' ELSE kind END FROM directory_entries WHERE id=? AND profile_id=? AND tree=? AND deleted=0", in.ID, owner, tree).Scan(&kind)
		if errors.Is(err, sql.ErrNoRows) {
			return "", core.ErrDirectory
		}
		if err != nil {
			return "", err
		}
		if tree == "notes" && kind == "text" && in.Action == "move" && in.Parent == "" {
			return "", core.ErrDirectory
		}
		if in.Action == "setQuickNoteDestination" && kind != "directory" {
			return "", core.ErrDirectory
		}
		if in.Action == "edit" && in.Kind != kind {
			return "", core.ErrDirectory
		}
	}
	switch in.Action {
	case "create", "move":
		position, err := destination(ctx, tx, owner, tree, in, now, revision)
		if err != nil {
			return "", err
		}
		if in.Action == "create" {
			in.ID = newID()
			var milestone any
			if in.Kind == "milestone" {
				var valid bool
				err = tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 "+workParents+" WHERE "+liveParents+" AND e.id=? AND e.type='wb07.milestone')", owner, in.Body).Scan(&valid)
				if err != nil {
					return "", err
				}
				if !valid {
					return "", core.ErrDirectory
				}
				milestone = in.Body
				in.Kind = "text"
				in.Body = ""
			}
			_, err = tx.ExecContext(ctx, "INSERT INTO directory_entries(id,profile_id,tree,parent,kind,label,body,position,created_at,modified_at,revision,milestone_id) VALUES(?,?,?,nullif(?,''),?,?,?,?,?,?,?,?)", in.ID, owner, tree, in.Parent, in.Kind, in.Label, in.Body, position, now, now, revision, milestone)
		} else {
			_, err = tx.ExecContext(ctx, "UPDATE directory_entries SET parent=nullif(?,''),position=?,modified_at=CASE WHEN tree='notes' AND kind='text' AND parent IS NULL THEN modified_at ELSE ? END,revision=? WHERE id=?", in.Parent, position, now, revision, in.ID)
		}
		if err != nil {
			return "", err
		}
	case "setQuickNoteDestination":
		_, err = tx.ExecContext(ctx, "UPDATE directory_versions SET quick_note_destination=nullif(?,'') WHERE profile_id=? AND tree='notes'", in.ID, owner)
	case "edit":
		_, err = tx.ExecContext(ctx, "UPDATE directory_entries SET label=?,body=?,modified_at=?,revision=? WHERE id=?", in.Label, in.Body, now, revision, in.ID)
	case "delete":
		// Remove all consumer payloads, retaining minimal identities for future reconciliation.
		_, err = tx.ExecContext(ctx, `WITH RECURSIVE subtree(id) AS (
    SELECT id FROM directory_entries WHERE id=? UNION ALL
    SELECT e.id FROM directory_entries e JOIN subtree s ON e.parent=s.id WHERE e.deleted=0
  ) UPDATE directory_entries SET parent=NULL,milestone_id=NULL,label='',body='',original_title='',position=0,deleted=1,modified_at=?,revision=? WHERE id IN subtree`, in.ID, now, revision)
	default:
		return "", core.ErrDirectory
	}
	if err != nil {
		return "", err
	}
	return in.ID, tx.Commit()
}

func destination(ctx context.Context, tx *sql.Tx, owner, tree string, in core.DirectoryChange, now string, revision int64) (int64, error) {
	if in.Parent != "" {
		var valid, cycle bool
		err := tx.QueryRowContext(ctx, `WITH RECURSIVE ancestors(id,parent,kind) AS (
    SELECT id,parent,kind FROM directory_entries WHERE id=? AND profile_id=? AND tree=? AND deleted=0
    UNION ALL SELECT e.id,e.parent,e.kind FROM directory_entries e JOIN ancestors a ON a.parent=e.id
  ) SELECT EXISTS(SELECT 1 FROM ancestors WHERE id=? AND kind='directory'), EXISTS(SELECT 1 FROM ancestors WHERE id=?)`, in.Parent, owner, tree, in.Parent, in.ID).Scan(&valid, &cycle)
		if err != nil {
			return 0, err
		}
		if !valid || cycle {
			return 0, core.ErrDirectory
		}
	}
	const siblings = " FROM directory_entries WHERE profile_id=? AND tree=? AND parent IS nullif(?,'') AND deleted=0"
	var pos int64
	if in.Before == "" {
		err := tx.QueryRowContext(ctx, "SELECT coalesce(max(position),-1)+1"+siblings, owner, tree, in.Parent).Scan(&pos)
		return pos, err
	}
	if in.Before == in.ID {
		return 0, core.ErrDirectory
	}
	err := tx.QueryRowContext(ctx, "SELECT position"+siblings+" AND id=?", owner, tree, in.Parent, in.Before).Scan(&pos)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, core.ErrDirectory
	}
	if err != nil {
		return 0, err
	}
	_, err = tx.ExecContext(ctx, "UPDATE directory_entries SET position=position+1,modified_at=?,revision=? WHERE profile_id=? AND tree=? AND parent IS nullif(?,'') AND deleted=0 AND position>=?", now, revision, owner, tree, in.Parent, pos)
	return pos, err
}
