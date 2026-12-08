package storage

import (
	"bytes"
	"context"
	"errors"
	"portfolio/internal/calc"
	"portfolio/internal/core"
	"testing"
)

func TestSpreadsheetAndChartLifecycle(t *testing.T) {
	ctx := context.Background()
	home := t.TempDir()
	s, owner, err := Open(ctx, home)
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	check(err)
	defer func() { s.Close() }()
	m := core.NewMenu(owner, s)
	_, err = m.CreateProject(ctx, "Research")
	check(err)
	scope, _ := inkRecoveryScope(t, ctx, m)
	if _, err = m.CreateFocus(ctx, scope, core.FocusCreation{InitialType: core.ChartType, Chart: &core.Chart{Type: "pie"}, Revision: 1, RequestID: testRequestID}); err == nil {
		t.Fatal("empty Chart Genesis")
	}
	receipt, err := m.CreateFocus(ctx, scope, core.FocusCreation{InitialType: core.SheetType, TableDimensions: core.TableDimensions{RowCount: 3, ColumnCount: 3}, Revision: 1, RequestID: testRequestID})
	check(err)
	d, err := m.FocusDetail(ctx, scope, receipt.FocusID)
	check(err)
	if d.Focus.Rect.X != 0 || len(d.Elements[0].Sheet.Rows) != 3 {
		t.Fatal(d)
	}
	mutate := func(in core.ElementChange) {
		t.Helper()
		in.FocusID = d.Focus.ID
		in.Revision = d.Focus.Revision
		d, err = m.ChangeElements(ctx, scope, in)
		check(err)
	}
	mutate(core.ElementChange{Action: "create", Type: core.SheetType})
	mutate(core.ElementChange{Action: "create", Type: core.ChartType})
	a, b, ch := d.Elements[0], d.Elements[1], d.Elements[2]
	patch := func(e core.Element, p core.SheetPatch) {
		t.Helper()
		var rev int64
		for _, i := range d.Elements {
			if i.ID == e.ID {
				rev = i.ContentRevision
			}
		}
		v, err := m.Computation(ctx, scope, "sheet", core.CalcRequest{FocusID: d.Focus.ID, ElementID: e.ID, ContentRevision: rev, Patch: &p})
		check(err)
		d = v.(core.FocusDetail)
	}
	input := func(e core.Element, r, c int, v string) core.CellInput {
		return core.CellInput{RowID: e.Sheet.Rows[r].ID, ColumnID: e.Sheet.Columns[c].ID, Input: v}
	}
	read := func(e core.Element, r, c int) calc.Value {
		t.Helper()
		v, err := m.Computation(ctx, scope, "sheet-page", core.CalcRequest{FocusID: d.Focus.ID, ElementID: e.ID, Row: r, Column: c, Rows: 1, Columns: 1})
		check(err)
		cells := v.(core.Page).Cells
		if len(cells) == 0 {
			return calc.Blank
		}
		return cells[0].Value
	}
	expect := func(e core.Element, r, c int, want calc.Value) {
		t.Helper()
		if got := read(e, r, c); got != want {
			t.Fatalf("cell(%d,%d)=%+v want %+v", r, c, got, want)
		}
	}
	src := func(in core.SourceCommand) core.NativeSource {
		t.Helper()
		items, err := m.ChangeSource(ctx, in)
		check(err)
		for _, it := range items {
			if it.Name == in.Name && it.Kind == in.Action {
				return it
			}
		}
		t.Fatal("missing source")
		return core.NativeSource{}
	}
	dom := src(core.SourceCommand{Action: "domain", Name: "Measurements"})
	ent := src(core.SourceCommand{Action: "entity", Name: "Sample", Domain: dom.ID})
	val := "4"
	at := src(core.SourceCommand{Action: "attribute", ParentID: ent.ID, Name: "Weight", ValueType: "decimal", Value: &val})
	first := input(a, 0, 0, "=RATE")
	first.Sources = map[string]core.Binding{"RATE": {Kind: "entity", EntityID: ent.ID, AttributeID: at.ID}}
	patch(a, core.SheetPatch{Cells: []core.CellInput{first, input(a, 1, 0, "2"), input(a, 0, 1, "=SUM(A1:A2)"), input(a, 0, 2, "=IF(FALSE,C1,0)")}})
	expect(a, 0, 2, calc.Error("cycle"))
	expect(a, 0, 1, calc.Number(6))
	b1 := input(b, 0, 0, "=SOURCE*2")
	b1.Sources = map[string]core.Binding{"SOURCE": {Kind: "sheet", ElementID: a.ID, RowID: a.Sheet.Rows[0].ID, ColumnID: a.Sheet.Columns[1].ID}}
	patch(b, core.SheetPatch{Cells: []core.CellInput{b1}})
	expect(b, 0, 0, calc.Number(12))
	series := core.ChartSeries{Label: "Calculated", Source: &core.Binding{Kind: "sheet", ElementID: b.ID, RowID: b1.RowID, ColumnID: b1.ColumnID}}
	chart := &core.Chart{Type: "line", Series: []core.ChartSeries{series}}
	req := core.CalcRequest{FocusID: d.Focus.ID, ElementID: ch.ID, ContentRevision: 1, Chart: chart}
	v, err := m.Computation(ctx, scope, "chart", req)
	check(err)
	d = v.(core.FocusDetail)
	if _, err = m.Computation(ctx, scope, "chart", req); !errors.Is(err, core.ErrConflict) {
		t.Fatal("stale chart", err)
	}
	projection := func() core.Projection {
		t.Helper()
		v, err := m.Computation(ctx, scope, "chart-projection", req)
		check(err)
		return v.(core.Projection)
	}
	p := projection()
	if *p.Series[0].Points[0].Y != 12 {
		t.Fatal(p)
	}
	val = "6"
	_, err = m.ChangeSource(ctx, core.SourceCommand{Action: "update", ID: at.ID, Revision: at.Revision, Name: "Weight", Value: &val})
	check(err)
	q := projection()
	if *q.Series[0].Points[0].Y != 16 || q.ProjectionRevision <= p.ProjectionRevision || q.Revision != p.Revision {
		t.Fatal(q)
	}
	// A cycle goes through the dormant branch of a sibling sheet. Repairing
	// the same input recovers the live chart while retaining both native IDs.
	cyclic := first
	cyclic.Input = "=IF(FALSE,OTHER,RATE)"
	cyclic.Sources = map[string]core.Binding{"RATE": first.Sources["RATE"], "OTHER": {Kind: "sheet", ElementID: b.ID, RowID: b1.RowID, ColumnID: b1.ColumnID}}
	patch(a, core.SheetPatch{Cells: []core.CellInput{cyclic}})
	expect(a, 0, 0, calc.Error("cycle"))
	expect(b, 0, 0, calc.Error("cycle"))
	patch(a, core.SheetPatch{Cells: []core.CellInput{first}})
	expect(b, 0, 0, calc.Number(16))
	patch(a, core.SheetPatch{Cells: []core.CellInput{input(a, 0, 2, "=B1+$A$2")}})
	expect(a, 0, 2, calc.Number(10))
	patch(a, core.SheetPatch{Copies: []core.CellCopy{{SourceRow: a.Sheet.Rows[0].ID, SourceColumn: a.Sheet.Columns[2].ID, RowID: a.Sheet.Rows[1].ID, ColumnID: a.Sheet.Columns[2].ID}}})
	expect(a, 1, 2, calc.Error("type"))
	newRow := newID()
	patch(a, core.SheetPatch{Axes: []core.AxisEdit{{Axis: "row", Action: "insert", ID: newRow, Index: 1}}, Cells: []core.CellInput{{RowID: newRow, ColumnID: first.ColumnID, Input: "3"}}})
	expect(a, 0, 1, calc.Number(11))
	mutate(core.ElementChange{Action: "duplicate", IDs: []string{a.ID, b.ID, ch.ID}})
	ca, cb, cc := d.Elements[3], d.Elements[4], d.Elements[5]
	if cc.Chart.Series[0].Source.ElementID != cb.ID || ca.Sheet.Rows[0].ID == a.Sheet.Rows[0].ID {
		t.Fatal("duplicate mapping")
	}
	expect(cb, 0, 0, calc.Number(22))
	patch(a, core.SheetPatch{Axes: []core.AxisEdit{{Axis: "row", Action: "delete", ID: a.Sheet.Rows[1].ID}}})
	expect(a, 0, 1, calc.Error("missing"))
	expect(cb, 0, 0, calc.Number(22))
	mutate(core.ElementChange{Action: "delete", IDs: []string{a.ID}, ConfirmedCount: 1})
	expect(b, 0, 0, calc.Error("missing"))
	if projection().Series[0].Points[0].Status != "missing" {
		t.Fatal("chart missing source")
	}
	b1.Sources["SOURCE"] = core.Binding{Kind: "entity", EntityID: ent.ID, AttributeID: at.ID}
	patch(b, core.SheetPatch{Cells: []core.CellInput{b1}})
	expect(b, 0, 0, calc.Number(12))
	// A Table and its chart duplicate together with fresh column identities.
	mutate(core.ElementChange{Action: "create", Type: core.TableType})
	table := d.Elements[len(d.Elements)-1]
	content := table.Structured
	content.Columns[0].Type = "integer"
	content.Rows[0].Cells[content.Columns[0].ID] = "9"
	d, err = m.SaveStructured(ctx, scope, core.StructuredChange{FocusID: d.Focus.ID, ElementID: table.ID, ContentRevision: 1, Structured: content})
	check(err)
	mutate(core.ElementChange{Action: "create", Type: core.ChartType, Chart: &core.Chart{Type: "line", Series: []core.ChartSeries{{Source: &core.Binding{Kind: "table", ElementID: table.ID, ColumnID: content.Columns[0].ID}}}}})
	tableChart := d.Elements[len(d.Elements)-1]
	mutate(core.ElementChange{Action: "duplicate", IDs: []string{tableChart.ID, table.ID}})
	copiedTable, copiedChart := d.Elements[len(d.Elements)-2], d.Elements[len(d.Elements)-1]
	mapped := copiedChart.Chart.Series[0].Source
	if mapped.ElementID != copiedTable.ID || mapped.ColumnID != copiedTable.Structured.Columns[0].ID || mapped.ColumnID == content.Columns[0].ID {
		t.Fatal("copied chart targeted original Table", mapped)
	}
	var archive bytes.Buffer
	check(m.ExportProfile(ctx, &archive))
	other, active, err := Open(ctx, t.TempDir())
	check(err)
	defer other.Close()
	ticket, err := other.InspectProfile(ctx, active, bytes.NewReader(archive.Bytes()))
	check(err)
	check(other.RestoreProfile(ctx, active, ticket.Ticket, ""))
	_, err = other.Switch(ctx, owner)
	check(err)
	verify := func(store *Store) {
		t.Helper()
		v, err := store.Computation(ctx, owner, scope, "chart-projection", req)
		check(err)
		if *v.(core.Projection).Series[0].Points[0].Y != 12 {
			t.Fatal("restore/restart result")
		}
		if _, err = store.Computation(ctx, active, scope, "chart-projection", req); err == nil {
			t.Fatal("foreign profile")
		}
	}
	verify(other)
	// Replace this disposable generation, then recover the previous computation
	// through the retained rollback after reopening the installation.
	b1.Input = "=SOURCE*3"
	patch(b, core.SheetPatch{Cells: []core.CellInput{b1}})
	expect(b, 0, 0, calc.Number(18))
	ticket, err = s.InspectProfile(ctx, owner, bytes.NewReader(archive.Bytes()))
	check(err)
	check(s.RestoreProfile(ctx, owner, ticket.Ticket, ticket.Name))
	check(s.Close())
	s, _, err = Open(ctx, home)
	check(err)
	verify(s)
	roll, err := s.RollbackInfo(ctx, owner)
	check(err)
	check(s.RestoreProfile(ctx, owner, roll.Ticket, roll.Name))
	restored, err := s.Computation(ctx, owner, scope, "chart-projection", req)
	check(err)
	if *restored.(core.Projection).Series[0].Points[0].Y != 18 {
		t.Fatal("rollback did not recalculate newer generation")
	}

}
