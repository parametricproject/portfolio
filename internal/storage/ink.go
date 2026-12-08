package storage

import (
	"context"
	"database/sql"
	_ "embed"
	"encoding/json"
	"errors"

	"portfolio/internal/core"
)

//go:embed workspace-ink.sql
var inkUpgrade string

// Bound both rendering and a single layer response, independently of backup capacity.
const maxVisibleMarks = 4096
const maxInkBytes = 8 << 20

type inkHistory struct{ revision, floor, cursor, tip int64 }

func (c *compositionTx) inkHistory() (inkHistory, error) {
	var h inkHistory
	err := c.tx.QueryRowContext(c.ctx, "SELECT revision,floor,cursor,tip FROM workspace_ink WHERE workspace_id=?", c.workspace).Scan(&h.revision, &h.floor, &h.cursor, &h.tip)
	if errors.Is(err, sql.ErrNoRows) {
		return inkHistory{revision: 1}, nil
	}
	return h, err
}

func (c *compositionTx) inkSnapshot(h inkHistory) (core.WorkspaceInk, error) {
	layer := core.WorkspaceInk{WorkspaceID: c.workspace, Revision: h.revision, CanUndo: h.cursor > h.floor, CanRedo: h.cursor < h.tip, Entries: []core.Annotation{}}
	rows, err := c.tx.QueryContext(c.ctx, `SELECT id,payload FROM workspace_marks WHERE workspace_id=? AND born<=? AND (erased IS NULL OR erased>?) ORDER BY born`, c.workspace, h.cursor, h.cursor)
	if err != nil {
		return layer, err
	}
	defer rows.Close()
	var used int
	for rows.Next() {
		var id string
		var raw []byte
		if err = rows.Scan(&id, &raw); err != nil {
			return layer, err
		}
		used += len(raw)
		if used > maxInkBytes || len(layer.Entries) >= maxVisibleMarks {
			return layer, core.ErrCapacity
		}
		var mark core.Annotation
		if err = json.Unmarshal(raw, &mark); err != nil {
			return layer, err
		}
		mark.ID = id
		layer.Entries = append(layer.Entries, mark)
	}
	return layer, rows.Err()
}

func (s *Store) WorkspaceInk(ctx context.Context, owner string, scope core.FocusScope) (core.WorkspaceInk, error) {
	return withComposition(ctx, s, owner, scope, func(c *compositionTx) (core.WorkspaceInk, error) {
		h, err := c.inkHistory()
		if err != nil {
			return core.WorkspaceInk{}, err
		}
		return c.inkSnapshot(h)
	})
}

// Retain immutable mark geometry. The two gesture positions encode its lifetime,
// so undo of a swept erase restores every mark with its identity and paint order.
func (c *compositionTx) recordInkGesture(h *inkHistory, in core.InkChange) error {
	exec := func(q string, args ...any) error { _, err := c.tx.ExecContext(c.ctx, q, args...); return err }
	if h.cursor < h.tip {
		if err := exec("DELETE FROM workspace_marks WHERE workspace_id=? AND born>?", c.workspace, h.cursor); err != nil {
			return err
		}
		if err := exec("UPDATE workspace_marks SET erased=NULL WHERE workspace_id=? AND erased>?", c.workspace, h.cursor); err != nil {
			return err
		}
	}
	h.cursor++
	h.tip = h.cursor
	if in.Action == "draw" {
		raw, err := json.Marshal(struct {
			Rect core.Rect         `json:"rect"`
			Draw *core.DrawContent `json:"draw"`
		}{*in.Rect, in.Draw})
		if err != nil {
			return err
		}
		if err = exec("INSERT INTO workspace_marks(id,workspace_id,born,payload) VALUES(?,?,?,?)", newID(), c.workspace, h.cursor, string(raw)); err != nil {
			return err
		}
	} else {
		for _, id := range in.IDs {
			r, err := c.tx.ExecContext(c.ctx, "UPDATE workspace_marks SET erased=? WHERE workspace_id=? AND id=? AND erased IS NULL", h.cursor, c.workspace, id)
			if err != nil {
				return err
			}
			n, err := r.RowsAffected()
			if err != nil {
				return err
			}
			if n != 1 {
				return core.ErrFocusMissing
			}
		}
	}
	if h.tip-h.floor > 64 {
		h.floor = h.tip - 64
		return exec("DELETE FROM workspace_marks WHERE workspace_id=? AND erased<=?", c.workspace, h.floor)
	}
	return nil
}

func (s *Store) ChangeWorkspaceInk(ctx context.Context, owner string, scope core.FocusScope, in core.InkChange) (core.WorkspaceInk, error) {
	var empty core.WorkspaceInk
	if !in.Valid() {
		return empty, core.ErrFocus
	}
	return withComposition(ctx, s, owner, scope, func(c *compositionTx) (core.WorkspaceInk, error) {
		h, err := c.inkHistory()
		if err != nil {
			return empty, err
		}
		if h.revision != in.Revision {
			return empty, core.ErrConflict
		}
		if h.revision == 1 {
			if _, err = c.tx.ExecContext(ctx, "INSERT INTO workspace_ink(workspace_id) VALUES(?)", c.workspace); err != nil {
				return empty, err
			}
		}
		switch in.Action {
		case "undo":
			if h.cursor == h.floor {
				return empty, core.ErrConflict
			}
			h.cursor--
		case "redo":
			if h.cursor == h.tip {
				return empty, core.ErrConflict
			}
			h.cursor++
		default:
			if err = c.recordInkGesture(&h, in); err != nil {
				return empty, err
			}
		}
		h.revision++
		_, err = c.tx.ExecContext(ctx, "UPDATE workspace_ink SET revision=?,floor=?,cursor=?,tip=? WHERE workspace_id=?", h.revision, h.floor, h.cursor, h.tip, c.workspace)
		if err != nil {
			return empty, err
		}
		return c.inkSnapshot(h)
	})
}
