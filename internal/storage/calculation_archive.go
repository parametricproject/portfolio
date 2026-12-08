package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"portfolio/internal/core"
	"slices"
)

// Check native content sizes before transferring untrusted SQLite values into Go.
func validateCalculationArchive(ctx context.Context, conn *sql.Conn) error {
	var bad bool
	err := conn.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM element_work w JOIN focus_elements e ON e.id=w.id
 WHERE e.type IN ('wb05.spreadsheet','wb02.chart') AND length(CAST(w.payload AS BLOB))>2097152)
 OR EXISTS(SELECT 1 FROM sheet_cells c JOIN focus_elements e ON e.id=c.sheet WHERE e.type<>'wb05.spreadsheet' OR length(c.format)>256 OR length(c.sources)>131072 OR length(c.bindings)>131072)
 OR EXISTS(SELECT 1 FROM sheet_cells WHERE length(structure)>65536)
 OR EXISTS(SELECT 1 FROM sheet_dependencies WHERE length(binding)>512 OR slot<0 OR slot>=256)
 OR EXISTS(SELECT e.focus_id FROM sheet_dependencies d JOIN focus_elements e ON d.sheet=e.id GROUP BY e.focus_id HAVING sum(cost)>100000)
 OR EXISTS(SELECT sheet FROM sheet_cells GROUP BY sheet HAVING count(*)>10000)
 OR EXISTS(SELECT 1 FROM sheet_cells c LEFT JOIN sheet_axis_history r ON r.id=c.row_id AND r.sheet=c.sheet LEFT JOIN sheet_axis_history a ON a.id=c.column_id AND a.sheet=c.sheet WHERE r.id IS NULL OR a.id IS NULL)
 OR (SELECT count(*) FROM projection_clock)<>1 OR EXISTS(SELECT 1 FROM projection_clock WHERE revision<1)`).Scan(&bad)
	if err != nil || bad {
		return core.ErrArchive
	}
	rows, err := conn.QueryContext(ctx, "SELECT e.id,e.focus_id,e.type,w.payload FROM element_work w JOIN focus_elements e ON e.id=w.id WHERE e.type IN ('wb05.spreadsheet','wb02.chart') ORDER BY e.id")
	if err != nil {
		return err
	}
	defer rows.Close()
	// Keep at most one target axis snapshot during streaming validation.
	cachedID := ""
	var cachedSheet *core.SheetInfo
	restoredCost := func(b core.Binding) (int, error) {
		if b.Kind != "sheet" || b.EndColumnID == "" || b.EndRowID == "" {
			return 1, nil
		}
		if cachedID != b.ElementID {
			cachedID = b.ElementID
			cachedSheet = nil
			var raw []byte
			err := conn.QueryRowContext(ctx, "SELECT w.payload FROM element_work w JOIN focus_elements e ON e.id=w.id WHERE e.type='wb05.spreadsheet' AND e.id=?", b.ElementID).Scan(&raw)
			if err != nil && !errors.Is(err, sql.ErrNoRows) {
				return 0, err
			}
			if err == nil {
				if json.Unmarshal(raw, &cachedSheet) != nil || cachedSheet == nil {
					return 0, core.ErrArchive
				}
			}
		}
		x := calculation{elements: map[string]core.Element{b.ElementID: {Sheet: cachedSheet}}}
		cost := x.dependencyCost(b)
		if cost > 4096 {
			cost = 1
		}
		return cost, nil
	}
	for rows.Next() {
		var id, focus, kind, raw string
		if err = rows.Scan(&id, &focus, &kind, &raw); err != nil {
			return err
		}
		if kind == core.ChartType {
			var ch core.Chart
			if json.Unmarshal([]byte(raw), &ch) != nil || !chartValid(&ch) {
				return core.ErrArchive
			}
			for _, series := range ch.Series {
				refs := append(slices.Clone(series.Entities), series.XEntities...)
				if series.Source != nil {
					refs = append(refs, *series.Source)
				}
				for _, b := range refs {
					if !archiveBinding(ctx, conn, b, focus) {
						return core.ErrArchive
					}
				}
			}
			continue
		}
		var s core.SheetInfo
		if json.Unmarshal([]byte(raw), &s) != nil || len(s.Rows) < 1 || len(s.Rows) > 4096 || len(s.Columns) < 1 || len(s.Columns) > 256 {
			return core.ErrArchive
		}
		seen := map[string]bool{}
		for _, axis := range [][]core.Axis{s.Rows, s.Columns} {
			for _, a := range axis {
				if !childID.MatchString(a.ID) || a.Size < 8 || a.Size > 4096 || seen[a.ID] {
					return core.ErrArchive
				}
				seen[a.ID] = true
			}
		}
		cells, err := conn.QueryContext(ctx, "SELECT row_id,column_id,input,structure,format,sources,bindings FROM sheet_cells WHERE sheet=?", id)
		if err != nil {
			return err
		}
		err = func() error {
			defer cells.Close()
			for cells.Next() {
				var r, c, input, structure, f, src, b string
				if err := cells.Scan(&r, &c, &input, &structure, &f, &src, &b); err != nil {
					return err
				}
				if axisIndex(s.Rows, r) < 0 || axisIndex(s.Columns, c) < 0 {
					return core.ErrArchive
				}
				var format core.CellFormat
				var sources, bindings map[string]core.Binding
				if json.Unmarshal([]byte(f), &format) != nil || json.Unmarshal([]byte(src), &sources) != nil || json.Unmarshal([]byte(b), &bindings) != nil || len(sources) > 256 || len(bindings) > 256 {
					return core.ErrArchive
				}
				for _, refs := range []map[string]core.Binding{sources, bindings} {
					for _, b := range refs {
						if !archiveBinding(ctx, conn, b, focus) {
							return core.ErrArchive
						}
					}
				}
				code, refs := expression(savedCell{CellInput: core.CellInput{Input: input, Sources: sources}, Bindings: bindings})
				raw, _ := json.Marshal(code)
				if string(raw) != structure {
					return core.ErrArchive
				}
				dep, err := conn.QueryContext(ctx, "SELECT slot,target,binding,cost FROM sheet_dependencies WHERE sheet=? AND row_id=? AND column_id=? ORDER BY slot", id, r, c)
				if err != nil {
					return err
				}
				err = func() error {
					defer dep.Close()
					n := 0
					for dep.Next() {
						var slot, cost int
						var target, raw string
						var binding core.Binding
						if err := dep.Scan(&slot, &target, &raw, &cost); err != nil {
							return err
						}
						if n >= len(refs) || slot != n || json.Unmarshal([]byte(raw), &binding) != nil || binding != refs[n] {
							return core.ErrArchive
						}
						want := binding.ElementID
						if binding.Kind == "entity" {
							want = binding.AttributeID
						}
						actualCost, err := restoredCost(binding)
						if err != nil {
							return err
						}
						if cost != actualCost {
							return core.ErrArchive
						}
						if target != want {
							return core.ErrArchive
						}
						n++
					}
					if n != len(refs) {
						return core.ErrArchive
					}
					return dep.Err()
				}()
				if err != nil {
					return err
				}

			}
			return cells.Err()
		}()
		if err != nil {
			return err
		}
	}
	return rows.Err()
}

func archiveBinding(ctx context.Context, db *sql.Conn, b core.Binding, focus string) bool {
	if b.Kind == "entity" {
		if !childID.MatchString(b.EntityID) || !childID.MatchString(b.AttributeID) || b.ElementID != "" || b.RowID != "" || b.ColumnID != "" || b.EndRowID != "" || b.EndColumnID != "" {
			return false
		}
		// Retirement clears the attribute's parent. The saved binding keeps
		// both original IDs so the consumer can display or repair the loss.
		var valid bool
		err := db.QueryRowContext(ctx, `SELECT a.kind='attribute' AND EXISTS (
			SELECT 1 FROM native_sources e WHERE e.id=? AND e.kind='entity' AND
			((a.deleted=0 AND e.deleted=0 AND a.parent_id=e.id) OR (a.deleted=1 AND a.parent_id IS NULL)))
			FROM native_sources a WHERE a.id=?`, b.EntityID, b.AttributeID).Scan(&valid)
		return err == nil && valid
	}
	if (b.Kind != "sheet" && b.Kind != "table") || !childID.MatchString(b.ElementID) {
		return false
	}
	for _, id := range []string{b.RowID, b.ColumnID, b.EndRowID, b.EndColumnID} {
		if id != "" && !childID.MatchString(id) {
			return false
		}
	}
	var parent, kind string
	err := db.QueryRowContext(ctx, "SELECT focus_id,type FROM focus_elements WHERE id=?", b.ElementID).Scan(&parent, &kind)
	return errors.Is(err, sql.ErrNoRows) || err == nil && parent == focus && (b.Kind == "sheet" && kind == core.SheetType || b.Kind == "table" && kind == core.TableType)
}
