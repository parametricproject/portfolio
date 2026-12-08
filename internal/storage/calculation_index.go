package storage

import (
	"encoding/json"
	"portfolio/internal/calc"
	"portfolio/internal/core"
	"strings"
)

// Store the expression's postorder instruction sequence and its source bindings.
// Re-parse bounded original input for reads, so executable state is never
// trusted to a restored database or a client.
func expression(cell savedCell) ([]string, []core.Binding) {
	if !strings.HasPrefix(cell.Input, "=") {
		return nil, nil
	}
	n, issue := calc.Parse(cell.Input)
	if issue != "" {
		return []string{"error:" + issue}, nil
	}
	code := []string{}
	refs := []core.Binding{}
	lookup := func(a *calc.Node) core.Binding {
		if a.Op != "ref" {
			return core.Binding{}
		}
		if b, ok := cell.Bindings[a.Token]; ok {
			return b
		}
		return cell.Sources[a.Token]
	}
	var walk func(*calc.Node)
	walk = func(a *calc.Node) {
		for _, arg := range a.Args {
			walk(arg)
		}
		code = append(code, a.Op+" "+a.Token)
	}
	walk(n)
	visitRefs(n, func(a *calc.Node) {
		if a.Op == "ref" {
			if b := lookup(a); b.Kind != "" {
				refs = append(refs, b)
			}
			return
		}
		l, r := lookup(a.Args[0]), lookup(a.Args[1])
		if l.Kind == "sheet" && r.Kind == "sheet" && l.ElementID == r.ElementID {
			l.EndRowID = r.RowID
			l.EndColumnID = r.ColumnID
			refs = append(refs, l)
		}
	})
	return code, refs
}
func (x *calculation) dependencyCost(b core.Binding) int {
	if b.EndRowID == "" || b.EndColumnID == "" {
		return 1
	}
	e := x.elements[b.ElementID]
	if e.Sheet == nil {
		return 1
	}
	s := e.Sheet
	r1, r2 := axisIndex(s.Rows, b.RowID), axisIndex(s.Rows, b.EndRowID)
	c1, c2 := axisIndex(s.Columns, b.ColumnID), axisIndex(s.Columns, b.EndColumnID)
	if min(r1, r2, c1, c2) < 0 {
		return 1
	}
	return (max(r1, r2) - min(r1, r2) + 1) * (max(c1, c2) - min(c1, c2) + 1)
}
func (x *calculation) indexCell(id string, cell savedCell, refs []core.Binding) error {
	if _, err := x.tx.ExecContext(x.ctx, "DELETE FROM sheet_dependencies WHERE sheet=? AND row_id=? AND column_id=?", id, cell.RowID, cell.ColumnID); err != nil {
		return err
	}
	for slot, b := range refs {
		cost := x.dependencyCost(b)
		if cost > 4096 {
			cost = 1
		} // oversized range evaluates to an explicit budget error
		raw, err := json.Marshal(b)
		if err != nil {
			return err
		}
		target := b.ElementID
		if b.Kind == "entity" {
			target = b.AttributeID
		}
		if _, err = x.tx.ExecContext(x.ctx, "INSERT INTO sheet_dependencies VALUES(?,?,?,?,?,?,?)", id, cell.RowID, cell.ColumnID, slot, target, string(raw), cost); err != nil {
			return err
		}
	}
	return nil
}
func (x *calculation) checkEdgeBudget(focus string) error {
	var count int
	if err := x.tx.QueryRowContext(x.ctx, `SELECT coalesce(sum(cost),0) FROM sheet_dependencies d JOIN focus_elements e ON e.id=d.sheet WHERE e.focus_id=?`, focus).Scan(&count); err != nil {
		return err
	}
	if count > 100000 {
		return core.ErrCalculationBudget
	}
	return nil
}
func (x *calculation) resizeDependencies(sheet string) error {
	rows, err := x.tx.QueryContext(x.ctx, `SELECT sheet,row_id,column_id,slot,binding,cost FROM sheet_dependencies WHERE target=? AND json_extract(binding,'$.endRowId') IS NOT NULL`, sheet)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var id, row, col, raw string
		var slot, old int
		if err = rows.Scan(&id, &row, &col, &slot, &raw, &old); err != nil {
			return err
		}
		var b core.Binding
		if err = json.Unmarshal([]byte(raw), &b); err != nil {
			return err
		}
		cost := x.dependencyCost(b)
		if cost > 4096 {
			return core.ErrCalculationBudget
		}
		if cost != old {
			if _, err = x.tx.ExecContext(x.ctx, "UPDATE sheet_dependencies SET cost=? WHERE sheet=? AND row_id=? AND column_id=? AND slot=?", cost, id, row, col, slot); err != nil {
				return err
			}
		}
	}
	return rows.Err()
}
