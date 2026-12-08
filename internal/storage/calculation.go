package storage

import (
	"context"
	"database/sql"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"portfolio/internal/calc"
	"portfolio/internal/core"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

//go:embed sheet.sql
var sheetUpgrade string

type cellKey struct{ sheet, row, col string }
type savedCell struct {
	core.CellInput
	Bindings map[string]core.Binding
}
type calcNode struct {
	cell         savedCell
	tree         *calc.Node
	dependencies []cellKey
	values       map[*calc.Node][]operand
	result       calc.Value
}
type operand struct {
	key     cellKey
	literal calc.Value
}
type calculation struct {
	*compositionTx
	preloaded          map[cellKey]savedCell
	positions          map[string]map[string]int
	elements           map[string]core.Element
	nodes              map[cellKey]*calcNode
	external           map[core.Binding]calc.Value
	ops, edges, memory int
}

func axisIndex(axis []core.Axis, id string) int {
	return slices.IndexFunc(axis, func(a core.Axis) bool { return a.ID == id })
}
func (c *compositionTx) calculator(d core.FocusDetail) *calculation {
	x := &calculation{compositionTx: c, elements: map[string]core.Element{}, nodes: map[cellKey]*calcNode{}, external: map[core.Binding]calc.Value{}, ops: 1000000, memory: 64 << 20}
	for _, e := range d.Elements {
		x.elements[e.ID] = e
	}
	return x
}

var errCalcBudget = core.ErrCalculationBudget

func (x *calculation) charge(ops, bytes int) error {
	x.ops -= ops
	x.memory -= bytes
	if x.ops < 0 || x.memory < 0 {
		return errCalcBudget
	}
	return x.ctx.Err()
}
func (c *compositionTx) readCell(k cellKey) (savedCell, error) {
	cell := savedCell{CellInput: core.CellInput{RowID: k.row, ColumnID: k.col}}
	var f, s, b string
	err := c.tx.QueryRowContext(c.ctx, "SELECT input,format,sources,bindings FROM sheet_cells WHERE sheet=? AND row_id=? AND column_id=?", k.sheet, k.row, k.col).Scan(&cell.Input, &f, &s, &b)
	if errors.Is(err, sql.ErrNoRows) {
		return cell, nil
	}
	if err != nil {
		return cell, err
	}
	return cell, decodeSaved(&cell, f, s, b)
}
func decodeSaved(cell *savedCell, f, s, b string) error {
	for _, v := range []struct {
		s    string
		dest any
	}{{f, &cell.Format}, {s, &cell.Sources}, {b, &cell.Bindings}} {
		if err := json.Unmarshal([]byte(v.s), v.dest); err != nil {
			return err
		}
	}
	return nil
}
func visitRefs(n *calc.Node, fn func(*calc.Node)) {
	if n.Op == "ref" || n.Op == ":" {
		fn(n)
		return
	}
	for _, a := range n.Args {
		visitRefs(a, fn)
	}
}
func bindCell(e core.Element, cell *savedCell) {
	cell.Bindings = map[string]core.Binding{}
	if !strings.HasPrefix(cell.Input, "=") {
		return
	}
	root, issue := calc.Parse(cell.Input)
	if issue != "" {
		return
	}
	var walk func(*calc.Node)
	walk = func(n *calc.Node) {
		if n.Op == "ref" {
			r, c, _, _, ok := calc.Address(n.Token)
			if ok {
				b := core.Binding{Kind: "sheet", ElementID: e.ID}
				if r < len(e.Sheet.Rows) && c < len(e.Sheet.Columns) {
					b.RowID = e.Sheet.Rows[r].ID
					b.ColumnID = e.Sheet.Columns[c].ID
				}
				cell.Bindings[n.Token] = b
			}
			return
		}
		for _, a := range n.Args {
			walk(a)
		}
	}
	walk(root)
}
func (x *calculation) externalValue(b core.Binding) calc.Value {
	if v, ok := x.external[b]; ok {
		return v
	}
	v := calc.Error("missing")
	switch b.Kind {
	case "entity":
		var typ, val string
		err := x.tx.QueryRowContext(x.ctx, `SELECT a.value_type,a.value FROM native_sources a JOIN native_sources e ON e.id=a.parent_id WHERE a.id=? AND e.id=? AND a.kind='attribute' AND e.kind='entity' AND a.deleted=0 AND e.deleted=0`, b.AttributeID, b.EntityID).Scan(&typ, &val)
		if err == nil {
			v = typedValue(typ, val)
		} else if !errors.Is(err, sql.ErrNoRows) {
			v = calc.Error("unavailable")
		}
	case "table":
		e := x.elements[b.ElementID]
		if e.Type == core.TableType && e.Structured != nil {
			w := e.Structured
			for _, col := range w.Columns {
				if col.ID != b.ColumnID {
					continue
				}
				for _, row := range w.Rows {
					if row.ID == b.RowID {
						v = x.tableValue(row, col)
						break
					}
				}
				break
			}
		}
	}
	x.external[b] = v
	return v
}
func typedValue(kind, s string) calc.Value {
	if s == "" {
		return calc.Blank
	}
	switch kind {
	case "integer", "decimal":
		v, err := strconv.ParseFloat(s, 64)
		if err != nil {
			return calc.Error("overflow")
		}
		return calc.Number(v)
	case "boolean":
		return calc.Bool(s == "true")
	case "text", "date":
		return calc.Text(s)
	}
	return calc.Error("type")
}
func (x *calculation) tableValue(row core.TableRow, col core.TableColumn) calc.Value {
	if col.Type == "projection" {
		var id string
		ent := row.Cells[col.EntityColumnID]
		if ent == "" {
			return calc.Blank
		}
		if err := x.tx.QueryRowContext(x.ctx, "SELECT id FROM native_sources WHERE parent_id=? AND schema_id=? AND deleted=0", ent, col.AttributeID).Scan(&id); err != nil {
			return calc.Error("missing")
		}
		return x.externalValue(core.Binding{Kind: "entity", EntityID: ent, AttributeID: id})
	}
	return typedValue(col.Type, row.Cells[col.ID])
}

// Row/column identities are disjoint within a sheet. Offset + 1 leaves
// zero available for missing endpoints without scanning an axis per edge.
func (x *calculation) axisPositions(e core.Element) (map[string]int, error) {
	if x.positions == nil {
		x.positions = map[string]map[string]int{}
	}
	if p := x.positions[e.ID]; p != nil {
		return p, nil
	}
	n := len(e.Sheet.Rows) + len(e.Sheet.Columns)
	if err := x.charge(n, n*96); err != nil {
		return nil, err
	}
	p := make(map[string]int, n)
	for i, a := range e.Sheet.Rows {
		p[a.ID] = i + 1
	}
	for i, a := range e.Sheet.Columns {
		p[a.ID] = i + 1
	}
	x.positions[e.ID] = p
	return p, nil
}
func (x *calculation) operands(b core.Binding) ([]operand, error) {
	one := func(v calc.Value) []operand { return []operand{{literal: v}} }
	if b.Kind != "sheet" {
		return one(x.externalValue(b)), nil
	}
	e := x.elements[b.ElementID]
	if e.Sheet == nil {
		return one(calc.Error("missing")), nil
	}
	s := e.Sheet
	positions, err := x.axisPositions(e)
	if err != nil {
		return nil, err
	}
	r, c := positions[b.RowID]-1, positions[b.ColumnID]-1
	r2, c2 := r, c
	if b.EndRowID != "" || b.EndColumnID != "" {
		r2, c2 = positions[b.EndRowID]-1, positions[b.EndColumnID]-1
	}
	if min(r, c, r2, c2) < 0 || max(r, r2) >= len(s.Rows) || max(c, c2) >= len(s.Columns) || s.Rows[r].ID != b.RowID || s.Columns[c].ID != b.ColumnID || b.EndRowID != "" && (s.Rows[r2].ID != b.EndRowID || s.Columns[c2].ID != b.EndColumnID) {
		return one(calc.Error("missing")), nil
	}
	lo, hi := min(r, r2), max(r, r2)
	left, right := min(c, c2), max(c, c2)
	size := (hi - lo + 1) * (right - left + 1)
	if size > 4096 {
		return one(calc.Error("budget")), nil
	}
	if err := x.charge(size, size*192); err != nil {
		return nil, err
	}
	out := make([]operand, 0, size)
	for i := lo; i <= hi; i++ {
		for j := left; j <= right; j++ {
			out = append(out, operand{key: cellKey{e.ID, s.Rows[i].ID, s.Columns[j].ID}})
		}
	}
	return out, nil
}
func (x *calculation) load(k cellKey) (*calcNode, error) {
	if n := x.nodes[k]; n != nil {
		return n, nil
	}
	cell, ok := x.preloaded[k]
	var err error
	if !ok {
		cell, err = x.readCell(k)
	}
	if err != nil {
		return nil, err
	}
	if err = x.charge(1, 768+len(cell.Input)*8+len(cell.Sources)*512+len(cell.Bindings)*512); err != nil {
		return nil, err
	}
	n := &calcNode{cell: cell, result: calc.Literal(cell.Input)}
	x.nodes[k] = n
	if !strings.HasPrefix(cell.Input, "=") {
		return n, nil
	}
	var issue string
	n.tree, issue = calc.Parse(cell.Input)
	if issue != "" {
		n.result = calc.Error(issue)
		return n, nil
	}
	var weight func(*calc.Node) int
	weight = func(a *calc.Node) int {
		total := 384 + len(a.Token)
		for _, v := range a.Args {
			total += weight(v)
		}
		return total
	}
	if err = x.charge(1, weight(n.tree)); err != nil {
		return nil, err
	}
	n.values = map[*calc.Node][]operand{}
	lookup := func(node *calc.Node) (core.Binding, bool) {
		if node.Op != "ref" {
			return core.Binding{}, false
		}
		b, ok := cell.Bindings[node.Token]
		if !ok {
			b, ok = cell.Sources[node.Token]
		}
		return b, ok
	}
	visitRefs(n.tree, func(node *calc.Node) {
		if err != nil {
			return
		}
		var b core.Binding
		var ok bool
		if node.Op == ":" {
			var end core.Binding
			b, ok = lookup(node.Args[0])
			end, ok2 := lookup(node.Args[1])
			if !ok || !ok2 || b.Kind != "sheet" || end.Kind != "sheet" || end.ElementID != b.ElementID || end.RowID == "" {
				n.values[node] = []operand{{literal: calc.Error("missing")}}
				return
			}
			b.EndRowID = end.RowID
			b.EndColumnID = end.ColumnID
		} else {
			b, ok = lookup(node)
			if !ok {
				n.values[node] = []operand{{literal: calc.Error("name")}}
				return
			}
		}
		var ops []operand
		ops, err = x.operands(b)
		n.values[node] = ops
		for _, v := range ops {
			if v.key.sheet != "" {
				n.dependencies = append(n.dependencies, v.key)
				x.edges++
			}
		}
		if x.edges > 100000 {
			err = errCalcBudget
		}
	})
	slices.SortFunc(n.dependencies, keyOrder)
	return n, err
}

// Two iterative DFS passes identify complete strongly connected components,
// including dormant IF branches. Finishing order puts dependencies first.
func (x *calculation) evaluate(roots []cellKey) error {
	seen := map[cellKey]bool{}
	reverse := map[cellKey][]cellKey{}
	var order []cellKey
	type frame struct {
		k cellKey
		i int
	}
	// Graph order is independent of page order and formula token order.
	roots = slices.Clone(roots)
	slices.SortFunc(roots, keyOrder)
	for _, k := range roots {
		if seen[k] {
			continue
		}
		seen[k] = true
		stack := []frame{{k, 0}}
		for len(stack) > 0 {
			f := &stack[len(stack)-1]
			n, err := x.load(f.k)
			if err != nil {
				return err
			}
			if f.i < len(n.dependencies) {
				v := n.dependencies[f.i]
				f.i++
				reverse[v] = append(reverse[v], f.k)
				if !seen[v] {
					seen[v] = true
					stack = append(stack, frame{v, 0})
				}
				continue
			}
			order = append(order, f.k)
			stack = stack[:len(stack)-1]
		}
	}
	clear(seen)
	for i := len(order) - 1; i >= 0; i-- {
		k := order[i]
		if seen[k] {
			continue
		}
		seen[k] = true
		group := []cellKey{k}
		for j := 0; j < len(group); j++ {
			for _, v := range reverse[group[j]] {
				if !seen[v] {
					seen[v] = true
					group = append(group, v)
				}
			}
		}
		if len(group) > 1 || slices.Contains(x.nodes[k].dependencies, k) {
			for _, v := range group {
				x.nodes[v].result = calc.Error("cycle")
				x.nodes[v].tree = nil
			}
		}
	}
	for _, k := range order {
		n := x.nodes[k]
		if n.tree == nil {
			continue
		}
		n.result = calc.Eval(n.tree, func(t *calc.Node) []calc.Value {
			ops := n.values[t]
			vals := make([]calc.Value, len(ops))
			for i, v := range ops {
				vals[i] = v.literal
				if v.key.sheet != "" {
					vals[i] = x.nodes[v.key].result
				}
			}
			return vals
		}, &x.ops)
		if err := x.charge(0, 0); err != nil {
			return err
		}
	}
	return nil
}

func (c *compositionTx) writePayload(id string, payload any) error {
	data, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	_, err = c.tx.ExecContext(c.ctx, "UPDATE element_work SET payload=? WHERE id=?", string(data), id)
	return err
}
func (c *compositionTx) claimAxis(sheet, id string) error {
	_, err := c.tx.ExecContext(c.ctx, "INSERT INTO sheet_axis_history VALUES(?,?)", id, sheet)
	if err != nil {
		return fmt.Errorf("%w: invalid or reused axis", core.ErrFocus)
	}
	return nil
}
func (c *compositionTx) createComputational(e core.Element, d core.TableDimensions) error {
	if _, err := c.tx.ExecContext(c.ctx, "INSERT INTO element_work VALUES(?,'{}')", e.ID); err != nil {
		return err
	}
	if e.Type == core.ChartType {
		if e.Chart == nil {
			e.Chart = &core.Chart{Type: "bar", Legend: true, Series: []core.ChartSeries{}}
		}
		if !chartValid(e.Chart) {
			return core.ErrFocus
		}
		return c.writePayload(e.ID, e.Chart)
	}
	if e.Sheet != nil {
		d.RowCount = len(e.Sheet.Rows)
		d.ColumnCount = len(e.Sheet.Columns)
	}
	if d.RowCount == 0 {
		d.RowCount = 4
		d.ColumnCount = 3
	}
	if d.RowCount < 1 || d.RowCount > 4096 || d.ColumnCount < 1 || d.ColumnCount > 256 {
		return core.ErrFocus
	}
	s := core.SheetInfo{}
	for _, axis := range []struct {
		count, size int
		out         *[]core.Axis
	}{{d.RowCount, 28, &s.Rows}, {d.ColumnCount, 96, &s.Columns}} {
		for i := range axis.count {
			id := newID()
			if err := c.claimAxis(e.ID, id); err != nil {
				return err
			}
			size := axis.size
			if e.Sheet != nil {
				if axis.out == &s.Rows {
					size = e.Sheet.Rows[i].Size
				} else {
					size = e.Sheet.Columns[i].Size
				}
			}
			*axis.out = append(*axis.out, core.Axis{ID: id, Size: size})
		}
	}
	return c.writePayload(e.ID, s)
}
func (x *calculation) validBinding(b core.Binding) bool {
	switch b.Kind {
	case "entity":
		return b.ElementID == "" && b.RowID == "" && b.ColumnID == "" && b.EndRowID == "" && b.EndColumnID == "" && childID.MatchString(b.EntityID) && childID.MatchString(b.AttributeID) && func() bool { v := x.externalValue(b); return v.Kind != "error" }()
	case "sheet", "table":
		if b.EntityID != "" || b.AttributeID != "" {
			return false
		}
		e, ok := x.elements[b.ElementID]
		if !ok {
			return false
		}
		if b.Kind == "sheet" {
			s := e.Sheet
			return s != nil && axisIndex(s.Rows, b.RowID) >= 0 && axisIndex(s.Columns, b.ColumnID) >= 0 && (b.EndColumnID == "" && b.EndRowID == "" || axisIndex(s.Rows, b.EndRowID) >= 0 && axisIndex(s.Columns, b.EndColumnID) >= 0)
		}
		if e.Type != core.TableType || b.EndRowID != "" || b.EndColumnID != "" {
			return false
		}
		return slices.ContainsFunc(e.Structured.Columns, func(c core.TableColumn) bool { return c.ID == b.ColumnID }) && (b.RowID == "" || slices.ContainsFunc(e.Structured.Rows, func(r core.TableRow) bool { return r.ID == b.RowID }))
	}
	return false
}

var aliasName = regexp.MustCompile("^[A-Z_][A-Z0-9_]{0,31}$")

func (x *calculation) storeCell(id string, c savedCell) error {
	if len(c.Input) > 4096 {
		return core.ErrCalculationBudget
	}
	if c.Input == "" && c.Format == (core.CellFormat{}) && len(c.Sources) == 0 {
		_, err := x.tx.ExecContext(x.ctx, "DELETE FROM sheet_cells WHERE sheet=? AND row_id=? AND column_id=?", id, c.RowID, c.ColumnID)
		return err
	}
	f, err := json.Marshal(c.Format)
	if err != nil {
		return err
	}
	s, err := json.Marshal(c.Sources)
	if err != nil {
		return err
	}
	b, err := json.Marshal(c.Bindings)
	if err != nil {
		return err
	}
	code, refs := expression(c)
	encoded, err := json.Marshal(code)
	if err != nil {
		return err
	}
	_, err = x.tx.ExecContext(x.ctx, `INSERT INTO sheet_cells VALUES(?,?,?,?,?,?,?,?) ON CONFLICT(sheet,row_id,column_id) DO UPDATE SET input=excluded.input,structure=excluded.structure,format=excluded.format,sources=excluded.sources,bindings=excluded.bindings`, id, c.RowID, c.ColumnID, c.Input, string(encoded), string(f), string(s), string(b))
	if err != nil {
		return err
	}
	return x.indexCell(id, c, refs)
}
func (c *compositionTx) changeAxis(e core.Element, a core.AxisEdit) error {
	axis := &e.Sheet.Rows
	limit, defaultSize, field := 4096, 28, "row_id"
	if a.Axis == "column" {
		axis = &e.Sheet.Columns
		limit, defaultSize, field = 256, 96, "column_id"
	} else if a.Axis != "row" {
		return core.ErrFocus
	}
	i := axisIndex(*axis, a.ID)
	if !childID.MatchString(a.ID) {
		return core.ErrFocus
	}
	switch a.Action {
	case "insert":
		if i >= 0 || len(*axis) >= limit || a.Index < 0 || a.Index > len(*axis) {
			return core.ErrFocus
		}
		if a.Size == 0 {
			a.Size = defaultSize
		}
		if a.Size < 8 || a.Size > 4096 {
			return core.ErrFocus
		}
		if err := c.claimAxis(e.ID, a.ID); err != nil {
			return err
		}
		*axis = slices.Insert(*axis, a.Index, core.Axis{ID: a.ID, Size: a.Size})
	case "resize":
		if i < 0 || a.Size < 8 || a.Size > 4096 {
			return core.ErrFocus
		}
		(*axis)[i].Size = a.Size
	case "move":
		if i < 0 || a.Index < 0 || a.Index >= len(*axis) {
			return core.ErrFocus
		}
		v := (*axis)[i]
		*axis = slices.Insert(slices.Delete(*axis, i, i+1), a.Index, v)
	case "delete":
		if i < 0 || len(*axis) == 1 {
			return core.ErrFocus
		}
		*axis = slices.Delete(*axis, i, i+1)
		_, err := c.tx.ExecContext(c.ctx, "DELETE FROM sheet_cells WHERE sheet=? AND "+field+"=?", e.ID, a.ID)
		return err
	default:
		return core.ErrFocus
	}
	return nil
}
func translateTo(e, destination core.Element, src savedCell, dr, dc int) (savedCell, error) {
	root, issue := calc.Parse(src.Input)
	if issue != "" {
		return src, nil
	}
	oldBindings := src.Bindings
	src.Bindings = map[string]core.Binding{}
	var changes []struct {
		n *calc.Node
		s string
	}
	var walk func(*calc.Node) error
	walk = func(n *calc.Node) error {
		if n.Op == "ref" {
			b, ok := oldBindings[n.Token]
			if !ok {
				return nil
			}
			_, _, ar, ac, _ := calc.Address(n.Token)
			r, c := axisIndex(e.Sheet.Rows, b.RowID), axisIndex(e.Sheet.Columns, b.ColumnID)
			if r < 0 || c < 0 {
				src.Bindings[n.Token] = b
				return nil
			}
			if !ar {
				r += dr
			}
			if !ac {
				c += dc
			}
			if r < 0 || c < 0 || r >= len(destination.Sheet.Rows) || c >= len(destination.Sheet.Columns) {
				return core.ErrFocus
			}
			tok := calc.Label(r, c, ar, ac)
			b.ElementID = destination.ID
			b.RowID = destination.Sheet.Rows[r].ID
			b.ColumnID = destination.Sheet.Columns[c].ID
			src.Bindings[tok] = b
			changes = append(changes, struct {
				n *calc.Node
				s string
			}{n, tok})
			return nil
		}
		for _, a := range n.Args {
			if err := walk(a); err != nil {
				return err
			}
		}
		return nil
	}
	if err := walk(root); err != nil {
		return src, err
	}
	for i := len(changes) - 1; i >= 0; i-- {
		v := changes[i]
		src.Input = src.Input[:v.n.Start] + v.s + src.Input[v.n.End:]
	}
	return src, nil
}
func (x *calculation) patch(e core.Element, p *core.SheetPatch) error {
	if p == nil {
		return core.ErrFocus
	}
	if len(p.Cells)+len(p.Copies) > 4096 || len(p.Axes) > 4096 {
		return core.ErrCalculationBudget
	}
	copies := make([]savedCell, len(p.Copies))
	for i, v := range p.Copies {
		source := e
		if v.SourceElementID != "" {
			source = x.elements[v.SourceElementID]
			if source.Sheet == nil {
				return core.ErrFocus
			}
			if source.ContentRevision != v.SourceRevision {
				return core.ErrConflict
			}
		}
		r, c := axisIndex(source.Sheet.Rows, v.SourceRow), axisIndex(source.Sheet.Columns, v.SourceColumn)
		dr, dc := axisIndex(e.Sheet.Rows, v.RowID), axisIndex(e.Sheet.Columns, v.ColumnID)
		if min(r, c, dr, dc) < 0 {
			return core.ErrFocus
		}
		cell, err := x.readCell(cellKey{source.ID, v.SourceRow, v.SourceColumn})
		if err != nil {
			return err
		}
		if err = x.charge(1, 1024+len(cell.Input)*12+(len(cell.Bindings)+len(cell.Sources))*640); err != nil {
			return err
		}
		cell, err = translateTo(source, e, cell, dr-r, dc-c)
		if err != nil {
			return err
		}
		cell.RowID = v.RowID
		cell.ColumnID = v.ColumnID
		copies[i] = cell
	}
	for _, a := range p.Axes {
		if err := x.changeAxis(e, a); err != nil {
			return err
		}
	}
	seen := map[cellKey]bool{}
	save := func(cell savedCell) error {
		k := cellKey{e.ID, cell.RowID, cell.ColumnID}
		if seen[k] || axisIndex(e.Sheet.Rows, k.row) < 0 || axisIndex(e.Sheet.Columns, k.col) < 0 {
			return core.ErrFocus
		}
		seen[k] = true
		return x.storeCell(e.ID, cell)
	}
	for _, cell := range copies {
		if err := save(cell); err != nil {
			return err
		}
	}
	for _, v := range p.Cells {
		if len(v.Input) > 4096 || len(v.Sources) > 256 {
			return core.ErrCalculationBudget
		}
		if !slices.Contains([]string{"", "general", "fixed2", "percent"}, v.Format.Number) || !slices.Contains([]string{"", "left", "center", "right"}, v.Format.Align) {
			return core.ErrFocus
		}
		old, err := x.readCell(cellKey{e.ID, v.RowID, v.ColumnID})
		if err != nil {
			return err
		}
		for alias, b := range v.Sources {
			_, _, _, _, address := calc.Address(alias)
			if b.Kind == "table" && b.RowID == "" {
				return core.ErrFocus
			}
			prior, retained := old.Sources[alias]
			if !aliasName.MatchString(alias) || address || alias == "TRUE" || alias == "FALSE" || (!retained || prior != b) && !x.validBinding(b) {
				return core.ErrFocus
			}
		}
		cell := savedCell{CellInput: v}
		display, labels := formulaDisplay(e, old)
		if old.Input == v.Input || display == v.Input {
			cell.Input = old.Input
			cell.Bindings = old.Bindings
		} else {
			bindCell(e, &cell)
			if tree, issue := calc.Parse(cell.Input); issue == "" {
				var retain func(*calc.Node)
				retain = func(n *calc.Node) {
					if n.Op == "ref" && strings.HasPrefix(n.Token, "_MISSING_") {
						if b, ok := labels[n.Token]; ok {
							cell.Bindings[n.Token] = b
						}
					}
					for _, a := range n.Args {
						retain(a)
					}
				}
				retain(tree)
			}
		}
		if err = save(cell); err != nil {
			return err
		}
	}
	var count int
	if err := x.tx.QueryRowContext(x.ctx, "SELECT count(*) FROM sheet_cells WHERE sheet=?", e.ID).Scan(&count); err != nil {
		return err
	}
	if count > 10000 {
		return core.ErrCalculationBudget
	}
	if len(p.Axes) > 0 {
		if err := x.writePayload(e.ID, e.Sheet); err != nil {
			return err
		}
		if err := x.resizeDependencies(e.ID); err != nil {
			return err
		}
	}
	return x.checkEdgeBudget(e.FocusID)
}
func (x *calculation) page(e core.Element, r core.CalcRequest) (core.Page, error) {
	out := core.Page{Revision: e.ContentRevision, Cells: []core.ComputedCell{}}
	if r.Rows < 1 || r.Rows > 4096 || r.Columns < 1 || r.Columns > 256 || r.Rows*r.Columns > 4096 || r.Row < 0 || r.Row >= len(e.Sheet.Rows) || r.Column < 0 || r.Column >= len(e.Sheet.Columns) {
		return out, core.ErrFocus
	}
	keys, err := x.pageCells(e.ID, e.Sheet.Rows[r.Row:min(r.Row+r.Rows, len(e.Sheet.Rows))], e.Sheet.Columns[r.Column:min(r.Column+r.Columns, len(e.Sheet.Columns))])
	if err != nil {
		return out, err
	}
	err = x.evaluate(keys)
	if err != nil && !errors.Is(err, errCalcBudget) {
		return out, err
	}
	for _, k := range keys {
		n := x.nodes[k]
		if err != nil {
			cell := x.preloaded[k]
			if cell.Input != "" || cell.Format != (core.CellFormat{}) {
				out.Cells = append(out.Cells, core.ComputedCell{CellInput: cell.CellInput, Value: calc.Error("budget")})
			}
			continue
		}
		if n.cell.Input != "" || n.cell.Format != (core.CellFormat{}) {
			v := n.cell.CellInput
			v.Input, _ = formulaDisplay(e, n.cell)
			out.Cells = append(out.Cells, core.ComputedCell{CellInput: v, Value: n.result, OriginalInput: n.cell.Input})
		}
	}
	return out, nil
}
func (s *Store) Computation(ctx context.Context, owner string, scope core.FocusScope, op string, r core.CalcRequest) (any, error) {
	return withComposition(ctx, s, owner, scope, func(c *compositionTx) (any, error) {
		x, err := c.calculationSources(r.FocusID)
		if err != nil {
			return nil, err
		}
		e, ok := x.elements[r.ElementID]
		if !ok {
			return nil, core.ErrFocusMissing
		}
		if op == "sheet-page" && e.Sheet != nil {
			out, err := x.page(e, r)
			if err == nil {
				err = c.tx.QueryRowContext(ctx, "SELECT revision FROM projection_clock WHERE id=1").Scan(&out.ProjectionRevision)
			}
			return out, err
		}
		if op == "chart-projection" && e.Chart != nil {
			out, err := x.project(e.Chart, e.ContentRevision)
			if err == nil {
				err = c.tx.QueryRowContext(ctx, "SELECT revision FROM projection_clock WHERE id=1").Scan(&out.ProjectionRevision)
			}
			return out, err
		}
		if e.Locked {
			return nil, core.ErrFocus
		}
		if e.ContentRevision != r.ContentRevision {
			return nil, core.ErrConflict
		}
		switch {
		case op == "sheet" && e.Sheet != nil:
			err = x.patch(e, r.Patch)
		case op == "chart" && e.Chart != nil:
			err = x.checkChart(r.Chart, e.Chart)
			if err == nil {
				err = c.writePayload(e.ID, r.Chart)
			}
		default:
			return nil, core.ErrFocus
		}
		if err != nil {
			return nil, err
		}
		return c.finishStructured(r.FocusID, e.ID)
	})
}

func keyOrder(a, b cellKey) int {
	if i := strings.Compare(a.sheet, b.sheet); i != 0 {
		return i
	}
	if i := strings.Compare(a.row, b.row); i != 0 {
		return i
	}
	return strings.Compare(a.col, b.col)
}

// Present current A1 labels while the database retains the consumer's input
// and binding IDs. A missing address must not acquire the occupant of its old
// coordinate when the consumer formats the cell or edits another operand.
func formulaDisplay(e core.Element, cell savedCell) (string, map[string]core.Binding) {
	root, issue := calc.Parse(cell.Input)
	if issue != "" {
		return cell.Input, cell.Bindings
	}
	labels := map[string]core.Binding{}
	var out strings.Builder
	last := 0
	var walk func(*calc.Node)
	walk = func(n *calc.Node) {
		if n.Op == "ref" {
			b, ok := cell.Bindings[n.Token]
			if !ok {
				return
			}
			r, c := axisIndex(e.Sheet.Rows, b.RowID), axisIndex(e.Sheet.Columns, b.ColumnID)
			token := n.Token
			if r >= 0 && c >= 0 {
				_, _, ar, ac, _ := calc.Address(n.Token)
				token = calc.Label(r, c, ar, ac)
			} else {
				if !strings.HasPrefix(token, "_MISSING_") {
					token = "_MISSING_" + strings.ReplaceAll(n.Token, "$", "_")
				}
			}
			out.WriteString(cell.Input[last:n.Start])
			out.WriteString(token)
			last = n.End
			labels[token] = b
		}
		for _, a := range n.Args {
			walk(a)
		}
	}
	walk(root)
	out.WriteString(cell.Input[last:])
	return out.String(), labels
}
