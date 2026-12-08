package storage

import (
	"encoding/json"
	"portfolio/internal/core"
)

// Map subordinate IDs after all sibling clones exist. This also handles sheets
// referring to Tables whose clone was inserted later in the layer order.
func (c *compositionTx) copyComputational(src core.FocusDetail, copies map[string]string) error {
	needed := false
	for _, e := range src.Elements {
		if copies[e.ID] != "" && (e.Sheet != nil || e.Chart != nil) {
			needed = true
			break
		}
	}
	if !needed {
		return nil
	}
	after, err := c.detail(src.Focus.ID)
	if err != nil {
		return err
	}
	x := c.calculator(after)
	children := map[string]map[string]string{}
	for _, e := range src.Elements {
		dest := copies[e.ID]
		if dest == "" {
			continue
		}
		names := map[string]string{}
		cl := x.elements[dest]
		if e.Sheet != nil {
			for i, a := range e.Sheet.Rows {
				names[a.ID] = cl.Sheet.Rows[i].ID
			}
			for i, a := range e.Sheet.Columns {
				names[a.ID] = cl.Sheet.Columns[i].ID
			}
		}
		if e.Type == core.TableType {
			for i, r := range e.Structured.Rows {
				names[r.ID] = cl.Structured.Rows[i].ID
			}
			for i, col := range e.Structured.Columns {
				names[col.ID] = cl.Structured.Columns[i].ID
			}
		}
		children[e.ID] = names
	}
	remapID := func(e, id string) string {
		if v := children[e][id]; v != "" {
			return v
		}
		return id
	}
	remap := func(b core.Binding) core.Binding {
		id := b.ElementID
		if dest := copies[id]; dest != "" {
			b.ElementID = dest
			b.RowID = remapID(id, b.RowID)
			b.ColumnID = remapID(id, b.ColumnID)
			b.EndRowID = remapID(id, b.EndRowID)
			b.EndColumnID = remapID(id, b.EndColumnID)
		}
		return b
	}
	for _, e := range src.Elements {
		dest := copies[e.ID]
		if dest == "" {
			continue
		}
		if e.Chart != nil {
			cl := x.elements[dest].Chart
			for i, s := range cl.Series {
				if s.Source != nil {
					cl.Series[i].CategoryColumnID = remapID(s.Source.ElementID, s.CategoryColumnID)
					b := remap(*s.Source)
					cl.Series[i].Source = &b
				}
			}
			if err = c.writePayload(dest, cl); err != nil {
				return err
			}
		}
		if e.Sheet == nil {
			continue
		}
		rows, err := c.tx.QueryContext(c.ctx, "SELECT row_id,column_id,input,format,sources,bindings FROM sheet_cells WHERE sheet=? ORDER BY row_id,column_id", e.ID)
		if err != nil {
			return err
		}
		err = func() error {
			defer rows.Close()
			for rows.Next() {
				var cell savedCell
				var f, s, b string
				if err := rows.Scan(&cell.RowID, &cell.ColumnID, &cell.Input, &f, &s, &b); err != nil {
					return err
				}
				for _, v := range []struct {
					data string
					dst  any
				}{{f, &cell.Format}, {s, &cell.Sources}, {b, &cell.Bindings}} {
					if err := json.Unmarshal([]byte(v.data), v.dst); err != nil {
						return err
					}
				}
				cell.RowID = remapID(e.ID, cell.RowID)
				cell.ColumnID = remapID(e.ID, cell.ColumnID)
				for name, b := range cell.Sources {
					cell.Sources[name] = remap(b)
				}
				for name, b := range cell.Bindings {
					cell.Bindings[name] = remap(b)
				}
				if err := x.storeCell(dest, cell); err != nil {
					return err
				}
			}
			return rows.Err()
		}()
		if err != nil {
			return err
		}
	}
	return x.checkEdgeBudget(src.Focus.ID)
}
