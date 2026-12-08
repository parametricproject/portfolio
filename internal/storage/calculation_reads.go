package storage

import (
	"encoding/json"
	"portfolio/internal/core"
)

// Exclude unrelated Workbench payloads. Charge for decoded structures before
// reading the requested Focus's computational sources into Go memory.
func (c *compositionTx) calculationSources(focus string) (*calculation, error) {
	f, err := c.focus(focus)
	if err != nil {
		return nil, err
	}
	x := c.calculator(core.FocusDetail{Focus: f})
	const from = " FROM focus_elements e JOIN element_work w ON w.id=e.id WHERE e.focus_id=? AND e.type IN ('wb03.table','wb05.spreadsheet','wb02.chart')"
	var estimate int
	if err = c.tx.QueryRowContext(c.ctx, "SELECT coalesce(sum(512+8*length(CAST(w.payload AS BLOB))),0)"+from, focus).Scan(&estimate); err != nil {
		return nil, err
	}
	if err = x.charge(1, estimate); err != nil {
		return nil, err
	}
	rows, err := c.tx.QueryContext(c.ctx, "SELECT e.id,e.type,e.content_revision,e.locked,w.payload"+from, focus)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		e := core.Element{FocusID: focus}
		var raw []byte
		if err = rows.Scan(&e.ID, &e.Type, &e.ContentRevision, &e.Locked, &raw); err != nil {
			return nil, err
		}
		var dest any
		switch e.Type {
		case core.TableType:
			dest = &e.Structured
		case core.ChartType:
			dest = &e.Chart
		default:
			dest = &e.Sheet
		}
		if err = json.Unmarshal(raw, dest); err != nil {
			return nil, err
		}
		x.elements[e.ID] = e
	}
	return x, rows.Err()
}
func (x *calculation) pageCells(id string, rows, cols []core.Axis) ([]cellKey, error) {
	encode := func(a []core.Axis) string {
		ids := make([]string, len(a))
		for i, v := range a {
			ids[i] = v.ID
		}
		data, _ := json.Marshal(ids)
		return string(data)
	}
	params := []any{id, encode(rows), encode(cols)}
	const from = " FROM sheet_cells WHERE sheet=? AND row_id IN (SELECT value FROM json_each(?)) AND column_id IN (SELECT value FROM json_each(?))"
	var estimated int
	if err := x.tx.QueryRowContext(x.ctx, "SELECT coalesce(sum(512+4*(length(CAST(input AS BLOB))+length(format)+length(bindings)+length(sources))),0)"+from, params...).Scan(&estimated); err != nil {
		return nil, err
	}
	if err := x.charge(1, estimated); err != nil {
		return nil, err
	}
	cells, err := x.tx.QueryContext(x.ctx, "SELECT row_id,column_id,input,format,sources,bindings"+from+" ORDER BY row_id,column_id", params...)
	if err != nil {
		return nil, err
	}
	defer cells.Close()
	var keys []cellKey
	x.preloaded = make(map[cellKey]savedCell)
	for cells.Next() {
		var cell savedCell
		var f, s, b string
		if err = cells.Scan(&cell.RowID, &cell.ColumnID, &cell.Input, &f, &s, &b); err != nil {
			return nil, err
		}
		if err = decodeSaved(&cell, f, s, b); err != nil {
			return nil, err
		}
		k := cellKey{id, cell.RowID, cell.ColumnID}
		keys = append(keys, k)
		x.preloaded[k] = cell
	}
	return keys, cells.Err()
}
