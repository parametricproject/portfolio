package storage

import (
	"context"
	"encoding/json"
	"math"
	"portfolio/internal/core"
	"reflect"
	"time"
)

func remapDraw(d *core.DrawContent, ids map[string]string) *core.DrawContent {
	if d == nil {
		return nil
	}
	clone := *d
	clone.Points = append([]core.Point(nil), d.Points...)
	for _, ptr := range []**core.DrawAnchor{&clone.Start, &clone.End} {
		if a := *ptr; a != nil {
			copy := *a
			if id := ids[a.TargetID]; id != "" {
				copy.TargetID = id
			}
			*ptr = &copy
		}
	}
	return &clone
}
func rotatePoint(p core.Point, degrees int) core.Point {
	s, c := math.Sincos(float64(degrees) * math.Pi / 180)
	return core.Point{X: p.X*c - p.Y*s, Y: p.X*s + p.Y*c}
}
func pointOn(e core.Element, p core.Point) core.Point {
	w, h := float64(e.Rect.Width), float64(e.Rect.Height)
	v := rotatePoint(core.Point{X: (p.X - .5) * w, Y: (p.Y - .5) * h}, e.Rotation)
	return core.Point{X: v.X + float64(e.Rect.X) + w/2, Y: v.Y + float64(e.Rect.Y) + h/2}
}
func relativeTo(e core.Element, p core.Point) core.Point {
	w, h := float64(e.Rect.Width), float64(e.Rect.Height)
	v := rotatePoint(core.Point{X: p.X - float64(e.Rect.X) - w/2, Y: p.Y - float64(e.Rect.Y) - h/2}, -e.Rotation)
	return core.Point{X: v.X/w + .5, Y: v.Y/h + .5}
}
func (c *compositionTx) detachDeleted(rows []core.Element, del map[string]bool) error {
	targets := map[string]core.Element{}
	for _, e := range rows {
		if del[e.ID] {
			targets[e.ID] = e
		}
	}
	for _, e := range rows {
		if e.Draw == nil || del[e.ID] {
			continue
		}
		d := remapDraw(e.Draw, nil)
		changed := false
		for i, ptr := range []**core.DrawAnchor{&d.Start, &d.End} {
			if a := *ptr; a != nil && del[a.TargetID] {
				d.Points[i] = relativeTo(e, pointOn(targets[a.TargetID], a.Point))
				*ptr = nil
				changed = true
			}
		}
		if changed {
			e.Draw = d
			if err := c.writeVisual(e, false); err != nil {
				return err
			}
		}
	}
	return nil
}
func (c *compositionTx) writeVisual(e core.Element, create bool) error {
	if !e.Visual.Valid(e.Type) {
		return core.ErrFocus
	}
	var payload any
	if e.Draw != nil {
		for _, a := range []*core.DrawAnchor{e.Draw.Start, e.Draw.End} {
			if a == nil {
				continue
			}
			var valid bool
			err := c.tx.QueryRowContext(c.ctx, `SELECT EXISTS(SELECT 1 FROM focus_elements t LEFT JOIN element_work w ON w.id=t.id WHERE t.id=? AND t.focus_id=? AND t.id<>? AND (t.type<>'wb04.draw' OR json_extract(w.payload,'$.kind') NOT IN ('line','arrow')))`, a.TargetID, e.FocusID, e.ID).Scan(&valid)
			if err != nil {
				return err
			}
			if !valid {
				return core.ErrFocus
			}
		}
		payload = e.Draw
	} else {
		item, err := source(c.ctx, c.tx, e.Image.SourceID)
		if err != nil {
			return err
		}
		if item.Kind != "file" {
			return core.ErrInvalid
		}
		if _, err = c.store.previewObject(c.ctx, c.owner, item); err != nil {
			return err
		}
		if _, err = c.tx.ExecContext(c.ctx, "DELETE FROM element_references WHERE element_id=?", e.ID); err != nil {
			return err
		}
		if _, err = c.tx.ExecContext(c.ctx, "INSERT INTO element_references VALUES(?,?)", e.ID, item.ID); err != nil {
			return err
		}
		payload = e.Image
	}
	data, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	if create {
		_, err = c.tx.ExecContext(c.ctx, "INSERT INTO element_work VALUES(?,?)", e.ID, string(data))
		return err
	}
	if _, err = c.tx.ExecContext(c.ctx, "UPDATE element_work SET payload=? WHERE id=?", string(data), e.ID); err != nil {
		return err
	}
	_, err = c.tx.ExecContext(c.ctx, "UPDATE focus_elements SET content_revision=content_revision+1 WHERE id=?", e.ID)
	return err
}
func (s *Store) SaveVisual(ctx context.Context, owner string, scope core.FocusScope, in core.VisualChange) (core.FocusDetail, error) {
	return withComposition(ctx, s, owner, scope, func(c *compositionTx) (core.FocusDetail, error) {
		d, err := c.detail(in.FocusID)
		if err != nil {
			return d, err
		}
		for _, e := range d.Elements {
			if e.ID != in.ElementID {
				continue
			}
			if e.Type != core.DrawType && e.Type != core.ImageType || e.Locked || !in.Visual.Valid(e.Type) {
				return d, core.ErrFocus
			}
			if e.ContentRevision != in.ContentRevision {
				return d, core.ErrConflict
			}
			if reflect.DeepEqual(e.Visual, in.Visual) {
				return d, nil
			}
			if e.Image != nil && e.Image.SourceID != in.Image.SourceID && in.Image.Crop != (core.Crop{Width: 1, Height: 1}) {
				return d, core.ErrFocus
			}
			if e.Draw != nil && e.Draw.Kind != in.Draw.Kind {
				return d, core.ErrFocus
			}
			e.Visual = in.Visual
			if err = c.writeVisual(e, false); err != nil {
				return d, err
			}
			if _, err = c.tx.ExecContext(ctx, "UPDATE focuses SET revision=revision+1,modified_at=? WHERE id=?", time.Now().UTC().Format(projectTimestamp), e.FocusID); err != nil {
				return d, err
			}
			return c.detail(in.FocusID)
		}
		return d, core.ErrFocusMissing
	})
}

func validateStoredVisuals(ctx context.Context, db queryer) error {
	rows, err := db.QueryContext(ctx, `SELECT e.type,w.payload FROM focus_elements e JOIN element_work w ON w.id=e.id WHERE e.type IN('wb04.draw','wb06.image')`)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var kind, payload string
		var v core.Visual
		if err = rows.Scan(&kind, &payload); err != nil {
			return err
		}
		var dst any = &v.Image
		if kind == core.DrawType {
			dst = &v.Draw
		}
		if len(payload) > 128<<10 || json.Unmarshal([]byte(payload), dst) != nil || !v.Valid(kind) {
			return core.ErrArchive
		}
	}
	if err = rows.Err(); err != nil {
		return err
	}
	rows.Close()
	rows, err = db.QueryContext(ctx, `SELECT 1 FROM element_references r JOIN focus_elements e ON e.id=r.element_id JOIN native_sources s ON s.id=r.source_id WHERE e.type='wb06.image' AND s.kind<>'file'
 UNION ALL SELECT 1 FROM element_work w JOIN focus_elements e ON e.id=w.id JOIN json_each(w.payload) a ON a.key IN('start','end') LEFT JOIN focus_elements t ON t.id=json_extract(a.value,'$.targetId') LEFT JOIN element_work tw ON tw.id=t.id WHERE e.type='wb04.draw' AND (t.id IS NULL OR t.focus_id<>e.focus_id OR (t.type='wb04.draw' AND json_extract(tw.payload,'$.kind') IN ('line','arrow'))) LIMIT 1`)
	if err != nil {
		return err
	}
	defer rows.Close()
	if rows.Next() {
		return core.ErrArchive
	}
	return rows.Err()
}
