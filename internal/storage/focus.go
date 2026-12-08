package storage

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"portfolio/internal/core"
	"reflect"
	"time"
)

//go:embed focus.sql
var focusUpgrade string

type compositionTx struct {
	store     *Store
	owner     string
	ctx       context.Context
	tx        *sql.Tx
	workspace string
	revision  int64
}

func withComposition[T any](ctx context.Context, s *Store, owner string, scope core.FocusScope, fn func(*compositionTx) (T, error)) (T, error) {
	var zero T
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return zero, err
	}
	defer tx.Rollback()
	c := compositionTx{store: s, owner: owner, ctx: ctx, tx: tx, workspace: scope.WorkspaceID}
	var setRevision int64
	err = tx.QueryRowContext(ctx, `SELECT p.workspace_revision,w.composition_revision FROM projects p
 JOIN workspaces w ON w.project_id=p.id
 WHERE p.id=? AND p.profile_id=? AND w.id=? AND p.deleted=0 AND w.deleted=0 AND (p.initiated=0 OR p.initiation_context=?) AND (? OR w.id=p.selected_workspace)`, scope.ProjectID, owner, scope.WorkspaceID, s.initiationContext(), s.client != nil).Scan(&setRevision, &c.revision)
	if errors.Is(err, sql.ErrNoRows) {
		return zero, core.ErrEnvironment
	}
	if err != nil {
		return zero, err
	}
	// Containment above establishes ownership. A departed tab can still have
	// an obsolete editor request in flight after its private navigation changes.
	if s.client != nil && s.client.WorkspaceID != "" && s.client.WorkspaceID != scope.WorkspaceID {
		return zero, core.ErrConflict
	}
	if setRevision != scope.WorkspaceRevision {
		return zero, core.ErrConflict
	}
	result, err := fn(&c)
	if err != nil {
		return zero, err
	}
	if err = tx.Commit(); err != nil {
		return zero, err
	}
	return result, nil
}

const focusQuery = `SELECT f.id,f.workspace_id,f.name,f.x,f.y,f.width,f.height,f.revision,f.created_at,f.modified_at,
 (SELECT count(*) FROM focus_elements e WHERE e.focus_id=f.id)
 FROM focuses f WHERE f.workspace_id=?`

func scanFocus(row interface{ Scan(...any) error }) (core.Focus, error) {
	var f core.Focus
	err := row.Scan(&f.ID, &f.WorkspaceID, &f.Name, &f.Rect.X, &f.Rect.Y, &f.Rect.Width, &f.Rect.Height, &f.Revision, &f.CreatedAt, &f.ModifiedAt, &f.ElementCount)
	if errors.Is(err, sql.ErrNoRows) {
		err = core.ErrFocusMissing
	}
	return f, err
}
func (c *compositionTx) composition() (core.Composition, error) {
	out := core.Composition{WorkspaceID: c.workspace, Revision: c.revision, Entries: []core.Focus{}}
	rows, err := c.tx.QueryContext(c.ctx, focusQuery+" ORDER BY f.position", c.workspace)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		f, err := scanFocus(rows)
		if err != nil {
			return out, err
		}
		out.Entries = append(out.Entries, f)
	}
	return out, rows.Err()
}
func (s *Store) Composition(ctx context.Context, owner string, scope core.FocusScope) (core.Composition, error) {
	return withComposition(ctx, s, owner, scope, (*compositionTx).composition)
}
func (c *compositionTx) focus(id string) (core.Focus, error) {
	return scanFocus(c.tx.QueryRowContext(c.ctx, focusQuery+" AND f.id=?", c.workspace, id))
}
func (s *Store) FocusDetail(ctx context.Context, owner string, scope core.FocusScope, id string) (core.FocusDetail, error) {
	return withComposition(ctx, s, owner, scope, func(c *compositionTx) (core.FocusDetail, error) { return c.detail(id) })
}
func (c *compositionTx) detail(id string) (core.FocusDetail, error) {
	f, err := c.focus(id)
	out := core.FocusDetail{Revision: c.revision, Focus: f, Elements: []core.Element{}}
	if err != nil {
		return out, err
	}
	rows, err := c.tx.QueryContext(c.ctx, `SELECT e.id,e.focus_id,e.type,e.x,e.y,e.width,e.height,e.position,coalesce(t.body,''),e.content_revision,e.rotation,e.group_id,e.locked,coalesce(t.spans,'[]'),coalesce(w.payload,'') FROM focus_elements e LEFT JOIN element_text t ON t.id=e.id LEFT JOIN element_work w ON w.id=e.id WHERE e.focus_id=? ORDER BY e.position`, id)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		var e core.Element
		var spans, payload string
		err = rows.Scan(&e.ID, &e.FocusID, &e.Type, &e.Rect.X, &e.Rect.Y, &e.Rect.Width, &e.Rect.Height, &e.Order, &e.Body, &e.ContentRevision, &e.Rotation, &e.GroupID, &e.Locked, &spans, &payload)
		if err != nil {
			return out, err
		}
		if payload != "" {
			var target any = &e.Work
			if e.Type == core.KanbanType || e.Type == core.TableType {
				target = &e.Structured
			}
			if e.Type == core.SheetType {
				target = &e.Sheet
			} else if e.Type == core.ChartType {
				target = &e.Chart
			}
			if e.Type == core.DrawType {
				target = &e.Draw
			} else if e.Type == core.ImageType {
				target = &e.Image
			}
			if err = json.Unmarshal([]byte(payload), target); err != nil {
				return out, err
			}
		}
		if spans != "[]" {
			if err = json.Unmarshal([]byte(spans), &e.Spans); err != nil {
				return out, err
			}
		}
		out.Elements = append(out.Elements, e)
	}
	return out, rows.Err()
}
func (s *Store) EditText(ctx context.Context, owner string, scope core.FocusScope, in core.TextChange) (core.FocusDetail, error) {
	return withComposition(ctx, s, owner, scope, func(c *compositionTx) (core.FocusDetail, error) {
		detail, err := c.detail(in.FocusID)
		if err != nil {
			return detail, err
		}
		for _, element := range detail.Elements {
			if element.ID != in.ElementID {
				continue
			}
			if element.Type != "wb08.text" {
				return detail, core.ErrFocus
			}
			if element.ContentRevision != in.ContentRevision {
				return detail, core.ErrConflict
			}
			if element.Locked {
				return detail, core.ErrFocus
			}
			if element.Spans != nil && in.Spans == nil {
				if element.Body == in.Body {
					return detail, nil
				}
				return detail, core.ErrConflict
			}
			if element.Body == in.Body && reflect.DeepEqual(element.Spans, normalizedSpans(in.Spans)) {
				return detail, nil
			}
			if err = c.writeText(element.ID, in.Body, in.Spans); err != nil {
				return detail, err
			}
			_, err = c.tx.ExecContext(ctx, "UPDATE focus_elements SET content_revision=content_revision+1 WHERE id=?", element.ID)
			if err != nil {
				return detail, err
			}
			_, err = c.tx.ExecContext(ctx, "UPDATE focuses SET revision=revision+1,modified_at=? WHERE id=?", time.Now().UTC().Format(projectTimestamp), in.FocusID)
			if err != nil {
				return detail, err
			}
			return c.detail(in.FocusID)
		}
		return detail, core.ErrFocusMissing
	})
}
func (c *compositionTx) receipt(id string) (core.FocusReceipt, []byte, error) {
	r := core.FocusReceipt{RequestID: id}
	var digest []byte
	err := c.tx.QueryRowContext(c.ctx, "SELECT focus_id,element_id,digest,first_in_project FROM genesis_receipts WHERE workspace_id=? AND request_id=?", c.workspace, id).Scan(&r.FocusID, &r.ElementID, &digest, &r.FirstInProject)
	if errors.Is(err, sql.ErrNoRows) {
		err = core.ErrFocusMissing
	}
	return r, digest, err
}
func (s *Store) Receipt(ctx context.Context, owner string, scope core.FocusScope, id string) (core.FocusReceipt, error) {
	return withComposition(ctx, s, owner, scope, func(c *compositionTx) (core.FocusReceipt, error) { r, _, err := c.receipt(id); return r, err })
}
func (c *compositionTx) advance() error {
	return c.tx.QueryRowContext(c.ctx, "UPDATE workspaces SET composition_revision=composition_revision+1 WHERE id=? RETURNING composition_revision", c.workspace).Scan(&c.revision)
}
func (s *Store) CreateFocus(ctx context.Context, owner string, scope core.FocusScope, g core.FocusCreation) (core.FocusReceipt, error) {
	return withComposition(ctx, s, owner, scope, func(c *compositionTx) (core.FocusReceipt, error) {
		hash := sha256.New()
		fmt.Fprintf(hash, "genesis/v1:%d:%d:%d:%s%d:%s", g.X, g.Y, len(g.Name), g.Name, len(g.Body), g.Body)
		if g.InitialType != "" || g.RowCount != 0 || g.ColumnCount != 0 {
			fmt.Fprintf(hash, ":v2:%s:%d:%d", g.InitialType, g.RowCount, g.ColumnCount)
		}
		if g.InitialRect != nil {
			b, e := json.Marshal(struct {
				R *core.Rect
				V core.Visual
			}{g.InitialRect, g.Visual})
			if e != nil {
				return core.FocusReceipt{}, e
			}
			hash.Write(b)
		}
		if g.Chart != nil {
			data, err := json.Marshal(g.Chart)
			if err != nil {
				return core.FocusReceipt{}, err
			}
			hash.Write(data)
		}
		digest := hash.Sum(nil)
		r, stored, err := c.receipt(g.RequestID)
		if err == nil {
			if !bytes.Equal(stored, digest) {
				return r, core.ErrRequestID
			}
			return r, nil
		}
		if !errors.Is(err, core.ErrFocusMissing) {
			return r, err
		}
		if g.Revision != c.revision {
			return r, core.ErrConflict
		}
		// Receipts survive Focus and Workspace deletion, so a previously emptied
		// composition never turns a later creation into a first placement.
		var initiated bool
		if err = c.tx.QueryRowContext(ctx, `SELECT p.initiated, NOT EXISTS (
          SELECT 1 FROM workspaces w JOIN genesis_receipts r ON r.workspace_id=w.id WHERE w.project_id=p.id)
          FROM projects p WHERE p.id=?`, scope.ProjectID).Scan(&initiated, &r.FirstInProject); err != nil {
			return r, err
		}
		if r.FirstInProject {
			g.X, g.Y = 0, 0
		}
		kind := g.InitialType
		if kind == "" {
			if initiated {
				kind = core.TextType
			} else {
				kind = "empty"
			}
		}
		if (initiated && kind == "empty") || (!initiated && kind != "empty") || kind != core.TextType && g.Body != "" {
			return r, core.ErrFocus
		}
		if initiated {
			if _, err = c.tx.ExecContext(ctx, "UPDATE projects SET initiated=0,initiation_context='',revision=revision+1,modified_at=? WHERE id=?", time.Now().UTC().Format(projectTimestamp), scope.ProjectID); err != nil {
				return r, err
			}
		}
		r.FocusID = newID()
		now := time.Now().UTC().Format(projectTimestamp)
		_, err = c.tx.ExecContext(ctx, `INSERT INTO focuses(id,workspace_id,name,x,y,width,height,created_at,modified_at,position)
   SELECT ?,?,?,?,?,?,?,?,?,COALESCE(MAX(position),-1)+1 FROM focuses WHERE workspace_id=?`, r.FocusID, c.workspace, g.Name, g.X, g.Y, core.FocusWidth, core.FocusHeight, now, now, c.workspace)
		if err != nil {
			return r, err
		}
		if kind != "empty" {
			r.ElementID = newID()
			rect, _ := core.InitialElementRect(kind, 0, 0)
			if g.InitialRect != nil {
				rect = *g.InitialRect
			}
			if err = c.insertElement(core.Element{Chart: g.Chart, Visual: g.Visual, ID: r.ElementID, FocusID: r.FocusID, Type: kind, Rect: rect, Body: g.Body}, g.TableDimensions); err != nil {
				return r, err
			}
		}
		if kind == core.ChartType {
			d, err := c.detail(r.FocusID)
			if err != nil {
				return r, err
			}
			x := c.calculator(d)
			if err = x.checkChart(g.Chart, nil); err != nil {
				return r, err
			}
			projection, err := x.project(g.Chart, 1)
			if err != nil {
				return r, err
			}
			if projection.Error != "" {
				return r, core.ErrFocus
			}
		}
		_, err = c.tx.ExecContext(ctx, `INSERT INTO genesis_receipts(workspace_id,request_id,digest,focus_id,element_id,first_in_project) VALUES(?,?,?,?,?,?)`, c.workspace, g.RequestID, digest, r.FocusID, r.ElementID, r.FirstInProject)
		if err != nil {
			return r, err
		}
		return r, c.advance()
	})
}
func (s *Store) ChangeFocus(ctx context.Context, owner string, scope core.FocusScope, in core.FocusChange) (core.Composition, error) {
	return withComposition(ctx, s, owner, scope, func(c *compositionTx) (core.Composition, error) {
		var out core.Composition
		f, err := c.focus(in.FocusID)
		if err != nil {
			return out, err
		}
		if in.Action != "layer" && f.Revision != in.Revision {
			return out, core.ErrConflict
		}
		switch in.Action {
		case "rename":
			if f.Name != in.Name {
				_, err = c.tx.ExecContext(ctx, "UPDATE focuses SET name=?,revision=revision+1,modified_at=? WHERE id=?", in.Name, time.Now().UTC().Format(projectTimestamp), f.ID)
			}
		case "rectangle":
			if f.Rect != in.Rect {
				r := in.Rect
				_, err = c.tx.ExecContext(ctx, `UPDATE focuses SET x=?,y=?,width=?,height=?,revision=revision+1,modified_at=? WHERE id=?`, r.X, r.Y, r.Width, r.Height, time.Now().UTC().Format(projectTimestamp), f.ID)
			}
		case "layer":
			if c.revision != in.CompositionRevision {
				return out, core.ErrConflict
			}
			err = c.moveLayer(f.ID, in.Step)
		case "delete":
			if c.revision != in.CompositionRevision {
				return out, core.ErrConflict
			}
			confirmation := f.Name
			if confirmation == "" {
				confirmation = f.ID
			}
			if confirmation != in.Confirmation || f.ElementCount != in.ElementCount {
				return out, core.ErrFocus
			}
			_, err = c.tx.ExecContext(ctx, "DELETE FROM focuses WHERE id=?", f.ID)
			if err == nil {
				err = c.advance()
			}
		default:
			return out, core.ErrFocus
		}
		if err != nil {
			return out, err
		}
		return c.composition()
	})
}

// Swap the nearest live sibling, including across gaps left by deletion.
func (c *compositionTx) moveLayer(id string, step int) error {
	var position, neighborPosition int64
	var neighbor string
	if err := c.tx.QueryRowContext(c.ctx, "SELECT position FROM focuses WHERE id=? AND workspace_id=?", id, c.workspace).Scan(&position); err != nil {
		return err
	}
	orderClause := "position > ? ORDER BY position ASC"
	if step == -1 {
		orderClause = "position < ? ORDER BY position DESC"
	}
	err := c.tx.QueryRowContext(c.ctx, "SELECT id,position FROM focuses WHERE workspace_id=? AND "+orderClause+" LIMIT 1", c.workspace, position).Scan(&neighbor, &neighborPosition)
	if errors.Is(err, sql.ErrNoRows) {
		return core.ErrFocus
	}
	if err != nil {
		return err
	}
	// Live positions are nonnegative. A transaction-local spare position
	// respects SQLite's immediate per-row uniqueness checks during the swap.
	setPosition := func(focus string, to int64) error {
		_, err := c.tx.ExecContext(c.ctx, "UPDATE focuses SET position=? WHERE workspace_id=? AND id=?", to, c.workspace, focus)
		return err
	}
	if err = setPosition(id, -1); err != nil {
		return err
	}
	if err = setPosition(neighbor, position); err != nil {
		return err
	}
	if err = setPosition(id, neighborPosition); err != nil {
		return err
	}
	return c.advance()
}
