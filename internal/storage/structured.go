package storage

import (
	"context"
	"encoding/json"
	"regexp"
	"slices"
	"strconv"
	"time"

	"portfolio/internal/core"
)

var childID = regexp.MustCompile("^[a-f0-9]{8}-[a-f0-9]{4}-[47][a-f0-9]{3}-[89ab][a-f0-9]{3}-[a-f0-9]{12}$")
var integerLiteral = regexp.MustCompile("^[+-]?[0-9]+$")
var decimalLiteral = regexp.MustCompile("^[+-]?([0-9]+([.][0-9]*)?|[.][0-9]+)$")

func elementForChange(d core.FocusDetail, id string, rev int64) (core.Element, error) {
	for _, e := range d.Elements {
		if e.ID == id {
			if e.Locked || e.Structured == nil {
				return e, core.ErrFocus
			}
			if e.ContentRevision != rev {
				return e, core.ErrConflict
			}
			return e, nil
		}
	}
	return core.Element{}, core.ErrFocusMissing
}

func (c *compositionTx) createStructured(e core.Element, d core.TableDimensions) error {
	w := core.StructuredContent{}
	if e.Type == core.KanbanType {
		w.Title = "Column"
		w.Cards = []core.Card{}
	} else {
		w.Title = "Table"
		if e.Structured == nil {
			if d.RowCount == 0 {
				d.RowCount, d.ColumnCount = 2, 2
			}
			for i := 0; i < d.ColumnCount; i++ {
				w.Columns = append(w.Columns, core.TableColumn{ID: newID(), Name: "Column " + strconv.Itoa(i+1), Type: "text"})
			}
			for i := 0; i < d.RowCount; i++ {
				w.Rows = append(w.Rows, core.TableRow{ID: newID(), Cells: map[string]string{}})
			}
		}
	}
	if e.Structured != nil {
		// Clone the payload before remapping subordinate IDs and view preferences.
		data, err := json.Marshal(e.Structured)
		if err != nil {
			return err
		}
		if err = json.Unmarshal(data, &w); err != nil {
			return err
		}
		ids := map[string]string{}
		for i := range w.Cards {
			w.Cards[i].ID = newID()
		}
		for i, col := range w.Columns {
			ids[col.ID] = newID()
			w.Columns[i].ID = ids[col.ID]
		}
		for i, col := range w.Columns {
			w.Columns[i].EntityColumnID = ids[col.EntityColumnID]
		}
		for i, row := range w.Rows {
			cells := map[string]string{}
			for id, v := range row.Cells {
				cells[ids[id]] = v
			}
			w.Rows[i] = core.TableRow{ID: newID(), Name: row.Name, Cells: cells}
		}
		if w.Sort != nil {
			w.Sort.ColumnID = ids[w.Sort.ColumnID]
		}
		if w.Filter != nil {
			w.Filter.ColumnID = ids[w.Filter.ColumnID]
		}
	}
	if _, err := c.tx.ExecContext(c.ctx, "INSERT INTO element_work VALUES(?,'{}')", e.ID); err != nil {
		return err
	}
	return c.writeStructured(e, &w, e.Structured != nil)
}
func validCell(kind, v string) bool {
	switch kind {
	case "text":
		return true
	case "integer":
		return integerLiteral.MatchString(v)
	case "decimal":
		return decimalLiteral.MatchString(v)
	case "boolean":
		return v == "true" || v == "false"
	case "date":
		return core.CivilDate(v)
	case "entity", "file":
		return uuid7.MatchString(v)
	}
	return false
}
func (c *compositionTx) writeStructured(e core.Element, w *core.StructuredContent, carry bool) error {
	if w == nil || !validTitle(w.Title) {
		return core.ErrFocus
	}
	refs := map[string]bool{}
	ref := func(id, kind string) error {
		var k string
		var deleted, retained bool
		err := c.tx.QueryRowContext(c.ctx, "SELECT kind,deleted,EXISTS(SELECT 1 FROM element_references WHERE element_id=? AND source_id=?) FROM native_sources WHERE id=?", e.ID, id, id).Scan(&k, &deleted, &retained)
		if err != nil || kind != "" && k != kind || kind == "" && k != "file" && k != "entity" || deleted && !carry && !retained {
			return core.ErrInvalid
		}
		refs[id] = true
		return nil
	}
	ids := map[string]bool{}
	claim := func(id string) bool {
		if !childID.MatchString(id) || ids[id] {
			return false
		}
		ids[id] = true
		return true
	}
	if e.Type == core.KanbanType {
		if w.Cards == nil || w.Columns != nil || w.Rows != nil || w.Sort != nil || w.Filter != nil {
			return core.ErrFocus
		}
		for _, card := range w.Cards {
			if !claim(card.ID) || !validTitle(card.Title) || card.References == nil {
				return core.ErrFocus
			}
			for _, key := range card.References {
				if err := ref(key, ""); err != nil {
					return err
				}
			}
		}
	} else {
		if w.Cards != nil || w.Columns == nil || w.Rows == nil {
			return core.ErrFocus
		}
		cols := map[string]string{}
		for _, col := range w.Columns {
			if !claim(col.ID) || !validTitle(col.Name) {
				return core.ErrFocus
			}
			switch col.Type {
			case "text", "integer", "decimal", "boolean", "date", "entity", "file", "projection":
			default:
				return core.ErrFocus
			}
			cols[col.ID] = col.Type
		}
		for _, col := range w.Columns {
			if col.Type == "projection" {
				if cols[col.EntityColumnID] != "entity" {
					return core.ErrFocus
				}
				if err := ref(col.AttributeID, "schema"); err != nil {
					return err
				}
			} else if col.EntityColumnID != "" || col.AttributeID != "" {
				return core.ErrFocus
			}
		}
		if w.Sort != nil && cols[w.Sort.ColumnID] == "" || w.Filter != nil && cols[w.Filter.ColumnID] == "" {
			return core.ErrFocus
		}
		for _, row := range w.Rows {
			if !claim(row.ID) || row.Cells == nil || (row.Name != "" && !validTitle(row.Name)) {
				return core.ErrFocus
			}
			for id, v := range row.Cells {
				k := cols[id]
				if !validCell(k, v) {
					return core.ErrFocus
				}
				if k == "file" || k == "entity" {
					if err := ref(v, k); err != nil {
						return err
					}
				}
			}
		}
	}
	for _, table := range []string{"structured_children", "element_references"} {
		if _, err := c.tx.ExecContext(c.ctx, "DELETE FROM "+table+" WHERE element_id=?", e.ID); err != nil {
			return err
		}
	}
	for id := range ids {
		if _, err := c.tx.ExecContext(c.ctx, "INSERT INTO structured_children VALUES(?,?)", id, e.ID); err != nil {
			return core.ErrConflict
		}
	}
	for id := range refs {
		if _, err := c.tx.ExecContext(c.ctx, "INSERT INTO element_references VALUES(?,?)", e.ID, id); err != nil {
			return err
		}
	}
	data, err := json.Marshal(w)
	if err != nil {
		return err
	}
	if len(data) > 112<<10 {
		return core.ErrFocus
	}
	_, err = c.tx.ExecContext(c.ctx, "UPDATE element_work SET payload=? WHERE id=?", string(data), e.ID)
	return err
}
func (c *compositionTx) finishStructured(focus string, ids ...string) (core.FocusDetail, error) {
	for _, id := range ids {
		if _, err := c.tx.ExecContext(c.ctx, "UPDATE focus_elements SET content_revision=content_revision+1 WHERE id=?", id); err != nil {
			return core.FocusDetail{}, err
		}
	}
	if _, err := c.tx.ExecContext(c.ctx, "UPDATE focuses SET revision=revision+1,modified_at=? WHERE id=?", time.Now().UTC().Format(projectTimestamp), focus); err != nil {
		return core.FocusDetail{}, err
	}
	return c.detail(focus)
}
func (s *Store) SaveStructured(ctx context.Context, owner string, scope core.FocusScope, in core.StructuredChange) (core.FocusDetail, error) {
	return withComposition(ctx, s, owner, scope, func(c *compositionTx) (core.FocusDetail, error) {
		d, err := c.detail(in.FocusID)
		if err != nil {
			return d, err
		}
		e, err := elementForChange(d, in.ElementID, in.ContentRevision)
		if err != nil {
			return d, err
		}
		if in.Structured == nil {
			return d, core.ErrFocus
		}
		if !validConversions(e.Structured, in.Structured, in.ConvertedColumns) {
			return d, core.ErrFocus
		}
		if err = c.writeStructured(e, in.Structured, false); err != nil {
			return d, err
		}
		return c.finishStructured(in.FocusID, e.ID)
	})
}
func (s *Store) TransferCard(ctx context.Context, owner string, scope core.FocusScope, in core.CardTransfer) (core.FocusDetail, error) {
	return withComposition(ctx, s, owner, scope, func(c *compositionTx) (core.FocusDetail, error) {
		d, err := c.detail(in.FocusID)
		if err != nil {
			return d, err
		}
		a, err := elementForChange(d, in.SourceID, in.SourceRevision)
		if err != nil {
			return d, err
		}
		b, err := elementForChange(d, in.DestinationID, in.DestinationRevision)
		if err != nil {
			return d, err
		}
		if a.ID == b.ID || a.Type != core.KanbanType || b.Type != core.KanbanType || in.Index < 0 || in.Index > len(b.Structured.Cards) {
			return d, core.ErrFocus
		}
		for i, card := range a.Structured.Cards {
			if card.ID != in.CardID {
				continue
			}
			a.Structured.Cards = slices.Delete(a.Structured.Cards, i, i+1)
			b.Structured.Cards = slices.Insert(b.Structured.Cards, in.Index, card)
			if err = c.writeStructured(a, a.Structured, true); err != nil {
				return d, err
			}
			if err = c.writeStructured(b, b.Structured, true); err != nil {
				return d, err
			}
			return c.finishStructured(in.FocusID, a.ID, b.ID)
		}
		return d, core.ErrFocusMissing
	})
}

// Visit supplied cell values by stable IDs, independently of row/column order.
// Review permission cannot turn an incompatible old value into an implicit loss.
func validConversions(old, next *core.StructuredContent, confirmed []string) bool {
	if len(old.Columns) == 0 {
		return true
	}
	types := make(map[string]string, len(old.Columns))
	for _, col := range old.Columns {
		types[col.ID] = col.Type
	}
	changed := map[string]string{}
	for _, col := range next.Columns {
		if oldType, ok := types[col.ID]; ok && oldType != col.Type {
			changed[col.ID] = col.Type
		}
	}
	if len(changed) == 0 {
		return true
	}
	allowed := map[string]bool{}
	for _, id := range confirmed {
		allowed[id] = true
	}
	rows := map[string]core.TableRow{}
	for _, row := range next.Rows {
		rows[row.ID] = row
	}
	for _, row := range old.Rows {
		for id, literal := range row.Cells {
			kind, converting := changed[id]
			if !converting {
				continue
			}
			value, present := rows[row.ID].Cells[id]
			if !allowed[id] || !present || !validCell(kind, literal) || !validCell(kind, value) {
				return false
			}
		}
	}
	return true
}
