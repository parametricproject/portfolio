package storage

import (
	"context"
	"encoding/json"
	"math"
	"portfolio/internal/core"
	"reflect"
	"time"
)

func normalizedSpans(s *core.TextSpans) *core.TextSpans {
	if s == nil || len(*s) == 0 {
		return nil
	}
	return s
}
func (c *compositionTx) writeText(id, body string, spans *core.TextSpans) error {
	data := []byte("[]")
	var err error
	if normalizedSpans(spans) != nil {
		data, err = json.Marshal(spans)
		if err != nil {
			return err
		}
	}
	// Retain an already missing reference in a saved document; reject introducing a foreign or deleted source.
	if spans != nil {
		for _, s := range *spans {
			if s.Reference != "" {
				var allowed bool
				err = c.tx.QueryRowContext(c.ctx, `SELECT EXISTS(SELECT 1 FROM native_sources WHERE id=? AND kind IN ('entity','attribute','file') AND
 (deleted=0 OR EXISTS(SELECT 1 FROM element_references WHERE element_id=? AND source_id=?)))`, s.Reference, id, s.Reference).Scan(&allowed)
				if err != nil {
					return err
				}
				if !allowed {
					return core.ErrInvalid
				}
			}
		}
	}
	if _, err = c.tx.ExecContext(c.ctx, "DELETE FROM element_references WHERE element_id=?", id); err != nil {
		return err
	}
	if spans != nil {
		for _, s := range *spans {
			if s.Reference != "" {
				if _, err = c.tx.ExecContext(c.ctx, "INSERT OR IGNORE INTO element_references VALUES(?,?)", id, s.Reference); err != nil {
					return err
				}
			}
		}
	}
	_, err = c.tx.ExecContext(c.ctx, "UPDATE element_text SET body=?,spans=? WHERE id=?", body, string(data), id)
	return err
}

type bounds struct{ l, t, r, b float64 }

func extent(e core.Element) bounds {
	r := e.Rect
	cx := float64(r.X) + float64(r.Width)/2
	cy := float64(r.Y) + float64(r.Height)/2
	sin, cos := math.Sincos(float64(e.Rotation) * math.Pi / 180)
	w := (math.Abs(cos)*float64(r.Width) + math.Abs(sin)*float64(r.Height)) / 2
	h := (math.Abs(sin)*float64(r.Width) + math.Abs(cos)*float64(r.Height)) / 2
	return bounds{cx - w, cy - h, cx + w, cy + h}
}
func (a bounds) union(b bounds) bounds {
	return bounds{math.Min(a.l, b.l), math.Min(a.t, b.t), math.Max(a.r, b.r), math.Max(a.b, b.b)}
}
func (b bounds) anchor(edge string) float64 {
	switch edge {
	case "left":
		return b.l
	case "right":
		return b.r
	case "center":
		return (b.l + b.r) / 2
	case "top":
		return b.t
	case "bottom":
		return b.b
	default:
		return (b.t + b.b) / 2
	}
}
func unit(e core.Element) string {
	if e.GroupID != "" {
		return e.GroupID
	}
	return e.ID
}

func (c *compositionTx) apply(d core.FocusDetail, in core.ElementChange) error {
	rows := d.Elements
	sel := map[string]bool{}
	groups := map[string]bool{}
	for _, id := range in.IDs {
		sel[id] = true
	}
	found := 0
	for _, e := range rows {
		if sel[e.ID] {
			found++
			if e.GroupID != "" {
				groups[e.GroupID] = true
			}
		}
	}
	if found != len(sel) {
		return core.ErrFocusMissing
	}
	boxes := map[string]bounds{}
	var total bounds
	for _, e := range rows {
		if groups[e.GroupID] {
			sel[e.ID] = true
		}
		if !sel[e.ID] {
			continue
		}
		if e.Locked && in.Action != "unlock" && in.Action != "lock" {
			return core.ErrFocus
		}
		b := extent(e)
		if len(boxes) == 0 {
			total = b
		} else {
			total = total.union(b)
		}
		key := unit(e)
		if old, ok := boxes[key]; ok {
			b = old.union(b)
		}
		boxes[key] = b
	}
	if in.Action == "align" && len(boxes) < 2 || in.Action == "group" && len(boxes) < 2 || in.Action == "delete" && in.ConfirmedCount != len(sel) {
		return core.ErrFocus
	}
	if (in.Action == "resize" || in.Action == "rotate") && (len(sel) != 1 || len(groups) != 0) {
		return core.ErrFocus
	}
	if in.Action == "ungroup" && len(groups) == 0 {
		return core.ErrFocus
	}
	orig := append([]core.Element(nil), rows...)
	newGroup := ""
	if in.Action == "group" {
		newGroup = newID()
	}
	copies := map[string]string{}
	if in.Action == "duplicate" {
		for id := range sel {
			copies[id] = newID()
		}
	}
	clonedGroups := map[string]string{}
	for i := range orig {
		e := &rows[i]
		if !sel[e.ID] {
			continue
		}
		switch in.Action {
		case "move":
			e.Rect.X += in.DX
			e.Rect.Y += in.DY
		case "resize":
			e.Rect = in.Rect
		case "rotate":
			e.Rotation = (e.Rotation + in.Degrees + 360) % 360
		case "group":
			e.GroupID = newGroup
		case "ungroup":
			e.GroupID = ""
		case "lock":
			e.Locked = true
		case "unlock":
			e.Locked = false
		case "align":
			delta := int64(math.Round(total.anchor(in.Edge) - boxes[unit(*e)].anchor(in.Edge)))
			if in.Edge == "left" || in.Edge == "center" || in.Edge == "right" {
				e.Rect.X += delta
			} else {
				e.Rect.Y += delta
			}
		case "duplicate":
			clone := *e
			clone.ID = copies[e.ID]
			clone.Draw = remapDraw(e.Draw, nil)
			clone.Rect.X += 16
			clone.Rect.Y += 16
			clone.ContentRevision = 1
			if clone.GroupID != "" {
				if clonedGroups[clone.GroupID] == "" {
					clonedGroups[clone.GroupID] = newID()
				}
				clone.GroupID = clonedGroups[clone.GroupID]
			}
			rows = append(rows, clone)
		}
	}
	if in.Action == "create" {
		rect, ok := in.CreationRect()
		if !ok {
			return core.ErrFocus
		}
		if in.Chart != nil {
			if in.Type != core.ChartType {
				return core.ErrFocus
			}
			if err := c.calculator(d).checkChart(in.Chart, nil); err != nil {
				return err
			}
		}
		rows = append(rows, core.Element{Chart: in.Chart, Visual: in.Visual, ID: newID(), FocusID: d.Focus.ID, Type: in.Type, ContentRevision: 1, Rect: rect})
	}
	if in.Action == "layer" {
		if in.Step == 1 {
			for i := len(rows) - 2; i >= 0; i-- {
				if sel[rows[i].ID] && !sel[rows[i+1].ID] {
					rows[i], rows[i+1] = rows[i+1], rows[i]
				}
			}
		} else {
			for i := 1; i < len(rows); i++ {
				if sel[rows[i].ID] && !sel[rows[i-1].ID] {
					rows[i], rows[i-1] = rows[i-1], rows[i]
				}
			}
		}
	}
	if in.Action == "delete" {
		if err := c.detachDeleted(rows, sel); err != nil {
			return err
		}
		keep := rows[:0]
		for _, e := range rows {
			if !sel[e.ID] {
				keep = append(keep, e)
			}
		}
		rows = keep
		for id := range sel {
			if _, err := c.tx.ExecContext(c.ctx, `INSERT INTO composition_tombstones SELECT id,focus_id,type,content_revision+1,strftime('%Y-%m-%dT%H:%M:%fZ','now') FROM focus_elements WHERE id=?`, id); err != nil {
				return err
			}
			if _, err := c.tx.ExecContext(c.ctx, "DELETE FROM focus_elements WHERE id=?", id); err != nil {
				return err
			}
		}
	}
	if reflect.DeepEqual(orig, rows) {
		return nil
	}
	// Only membership and layer changes need transient positions to avoid
	// unique-index collisions. A move of one Element touches that Element alone.
	stackChanged := len(orig) != len(rows)
	previous := make(map[string]core.Element, len(orig))
	for i, e := range orig {
		previous[e.ID] = e
		if !stackChanged && rows[i].ID != e.ID {
			stackChanged = true
		}
	}
	if stackChanged {
		if _, err := c.tx.ExecContext(c.ctx, "UPDATE focus_elements SET position=position+(SELECT max(position)-min(position)+? FROM focus_elements WHERE focus_id=?) WHERE focus_id=?", len(rows)+2, d.Focus.ID, d.Focus.ID); err != nil {
			return err
		}
	}
	for i, e := range rows {
		if !core.ElementRectValid(e.Rect) {
			return core.ErrFocus
		}
		old, exists := previous[e.ID]
		if stackChanged {
			e.Order = int64(i)
		}
		if !exists {
			if err := c.insertElement(e, in.TableDimensions); err != nil {
				return err
			}
			continue
		}
		if !stackChanged && old == e {
			continue
		}
		r := e.Rect
		if _, err := c.tx.ExecContext(c.ctx, "UPDATE focus_elements SET x=?,y=?,width=?,height=?,position=?,rotation=?,group_id=?,locked=? WHERE id=?", r.X, r.Y, r.Width, r.Height, e.Order, e.Rotation, e.GroupID, e.Locked, e.ID); err != nil {
			return err
		}
	}
	if err := c.copyComputational(d, copies); err != nil {
		return err
	}
	// Both ends may have been duplicated in reverse layer order. Remap after all clones exist.
	for _, source := range orig {
		dest := copies[source.ID]
		if dest == "" || source.Draw == nil {
			continue
		}
		payload, err := json.Marshal(remapDraw(source.Draw, copies))
		if err != nil {
			return err
		}
		if _, err = c.tx.ExecContext(c.ctx, "UPDATE element_work SET payload=? WHERE id=?", string(payload), dest); err != nil {
			return err
		}
	}
	_, err := c.tx.ExecContext(c.ctx, "UPDATE focuses SET revision=revision+1,modified_at=? WHERE id=?", time.Now().UTC().Format(projectTimestamp), d.Focus.ID)
	return err
}
func (s *Store) ChangeElements(ctx context.Context, owner string, scope core.FocusScope, in core.ElementChange) (core.FocusDetail, error) {
	return withComposition(ctx, s, owner, scope, func(c *compositionTx) (core.FocusDetail, error) {
		d, err := c.detail(in.FocusID)
		if err != nil {
			return d, err
		}
		if d.Focus.Revision != in.Revision {
			return d, core.ErrConflict
		}
		if err = c.apply(d, in); err != nil {
			return d, err
		}
		return c.detail(in.FocusID)
	})
}

func (c *compositionTx) insertElement(e core.Element, dimensions core.TableDimensions) error {
	r := e.Rect
	_, err := c.tx.ExecContext(c.ctx, `INSERT INTO focus_elements(id,focus_id,type,x,y,width,height,position,rotation,group_id,locked) VALUES(?,?,?,?,?,?,?,?,?,?,?)`, e.ID, e.FocusID, e.Type, r.X, r.Y, r.Width, r.Height, e.Order, e.Rotation, e.GroupID, e.Locked)
	if err != nil {
		return err
	}
	switch e.Type {
	case core.SheetType, core.ChartType:
		return c.createComputational(e, dimensions)
	case core.DrawType, core.ImageType:
		return c.writeVisual(e, true)
	case core.KanbanType, core.TableType:
		return c.createStructured(e, dimensions)
	case core.ListType, core.MilestoneType:
		return c.createWork(e)
	case core.TextType:
		if _, err = c.tx.ExecContext(c.ctx, "INSERT INTO element_text(id,body) VALUES(?,?)", e.ID, e.Body); err != nil {
			return err
		}
		if e.Spans != nil {
			// Trusted duplication may carry a previously retired source.
			for _, span := range *e.Spans {
				if span.Reference != "" {
					if _, err = c.tx.ExecContext(c.ctx, "INSERT OR IGNORE INTO element_references VALUES(?,?)", e.ID, span.Reference); err != nil {
						return err
					}
				}
			}
			return c.writeText(e.ID, e.Body, e.Spans)
		}
		return nil
	default:
		return core.ErrFocus
	}
}
