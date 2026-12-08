package storage

import (
	"context"
	"errors"
	"path/filepath"
	"portfolio/internal/calc"
	"portfolio/internal/core"
	"strings"
	"testing"
)

func TestComputationalMigrationRollbackRetry(t *testing.T) {
	ctx := context.Background()
	db, err := openDB(filepath.Join(t.TempDir(), "profile.sqlite3"), true)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	id := newID()
	if err = initializeVersion(ctx, db, id, "Retained", true, 19); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec("INSERT INTO projects(id,profile_id,name,revision,created_at,modified_at) VALUES('stable',?,'Existing',17,'prior','same');CREATE TABLE sheet_cells(collision INTEGER)", id); err != nil {
		t.Fatal(err)
	}
	if initialize(ctx, db, id, "Retained", false) == nil {
		t.Fatal("migration unexpectedly succeeded")
	}
	var ver, kinds int
	if err = db.QueryRow("SELECT user_version,(SELECT count(*) FROM element_types) FROM pragma_user_version").Scan(&ver, &kinds); err != nil || ver != 19 || kinds != 7 {
		t.Fatal(ver, kinds, err)
	}
	if _, err = db.Exec("DROP TABLE sheet_cells"); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err = initialize(ctx, db, id, "Retained", false); err != nil {
			t.Fatal(err)
		}
	}
	var name string
	var rev int
	if err = db.QueryRow("SELECT name,revision FROM projects WHERE id='stable' AND profile_id=?", id).Scan(&name, &rev); err != nil || name != "Existing" || rev != 17 {
		t.Fatal(name, rev, err)
	}
}
func TestCalculationBudgetAbort(t *testing.T) {
	x := &calculation{compositionTx: &compositionTx{ctx: context.Background()}, ops: 10, memory: 100}
	if err := x.charge(11, 0); !errors.Is(err, errCalcBudget) {
		t.Fatal(err)
	}
	x.ops = 100
	if err := x.charge(0, 101); !errors.Is(err, errCalcBudget) {
		t.Fatal(err)
	}
	root, issue := calc.Parse("=SUM(A1:A9)")
	if issue != "" {
		t.Fatal(issue)
	}
	budget := 4
	v := calc.Eval(root, func(*calc.Node) []calc.Value { return make([]calc.Value, 9) }, &budget)
	if v != calc.Error("budget") {
		t.Fatal(v)
	}
}
func TestNativeChartRulesAndTableView(t *testing.T) {
	val := func(f float64) *float64 { return &f }
	x := &calculation{compositionTx: &compositionTx{ctx: context.Background()}, elements: map[string]core.Element{}, ops: 1000000, memory: 64 << 20}
	chart := func(kind string, pts ...core.ChartPoint) core.Projection {
		t.Helper()
		p, err := x.project(&core.Chart{Type: kind, Series: []core.ChartSeries{{Points: pts}}}, 2)
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	if p := chart("pie", core.ChartPoint{Y: val(-2)}); p.Error != "negative_pie" {
		t.Fatal(p)
	}
	if p := chart("pie", core.ChartPoint{Y: val(0)}); p.Error != "invalid_pie_total" {
		t.Fatal(p)
	}
	if p := chart("scatter", core.ChartPoint{Y: val(2)}); p.Series[0].Points[0].Status != "missing_x" {
		t.Fatal(p)
	}
	if p := chart("scatter", core.ChartPoint{X: val(0), Y: val(0)}); p.Error != "" || *p.Series[0].Points[0].X != 0 {
		t.Fatal(p)
	}
	w := &core.StructuredContent{Columns: []core.TableColumn{{ID: "n", Type: "integer"}, {ID: "k", Type: "text"}}, Rows: []core.TableRow{{ID: "2", Cells: map[string]string{"n": "2", "k": "yes b"}}, {ID: "3", Cells: map[string]string{"n": "30", "k": "skip"}}, {ID: "0", Cells: map[string]string{"k": "yes c"}}, {ID: "1", Cells: map[string]string{"n": "1", "k": "yes a"}}}, Filter: &core.TableFilter{ColumnID: "k", Text: "YES"}, Sort: &core.TableSort{ColumnID: "n"}}
	x.elements["table"] = core.Element{ID: "table", Type: core.TableType, Structured: w}
	ch := core.Chart{Type: "bar", Series: []core.ChartSeries{{Source: &core.Binding{Kind: "table", ElementID: "table", ColumnID: "n"}, CategoryColumnID: "k"}}}
	for _, desc := range []bool{false, true} {
		w.Sort.Descending = desc
		p, err := x.project(&ch, 2)
		if err != nil {
			t.Fatal(err)
		}
		pts := p.Series[0].Points
		if len(pts) != 3 || pts[2].Y != nil || (*pts[0].Y == 2) != desc {
			t.Fatal(pts)
		}
	}
	full := &core.Chart{Type: "bar", Series: []core.ChartSeries{{Points: make([]core.ChartPoint, 4096)}, {Source: &core.Binding{Kind: "sheet", ElementID: "gone"}}}}
	capResult, err := x.project(full, 1)
	if err != nil || capResult.Error != "budget" || len(capResult.Series) != 0 {
		t.Fatal("missing placeholder exceeded cap", err)
	}
	if chartValid(&core.Chart{Type: "bar", Series: make([]core.ChartSeries, 17)}) || chartValid(&core.Chart{Type: "bar", Series: []core.ChartSeries{{Points: make([]core.ChartPoint, 4097)}}}) {
		t.Fatal("oversized chart accepted")
	}
}

func TestSheetRangeBudgetAndAxisTransactions(t *testing.T) {
	ctx := context.Background()
	s, owner, err := Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	m := core.NewMenu(owner, s)
	_, err = m.CreateProject(ctx, "Bounds")
	if err != nil {
		t.Fatal(err)
	}
	scope, _ := inkRecoveryScope(t, ctx, m)
	r, err := m.CreateFocus(ctx, scope, core.FocusCreation{Revision: 1, RequestID: testRequestID, InitialType: core.SheetType, TableDimensions: core.TableDimensions{RowCount: 64, ColumnCount: 65}})
	if err != nil {
		t.Fatal(err)
	}
	d, err := m.FocusDetail(ctx, scope, r.FocusID)
	if err != nil {
		t.Fatal(err)
	}
	e := d.Elements[0]
	sheet := e.Sheet
	apply := func(rev int64, p core.SheetPatch) error {
		_, err := m.Computation(ctx, scope, "sheet", core.CalcRequest{FocusID: r.FocusID, ElementID: e.ID, ContentRevision: rev, Patch: &p})
		return err
	}
	rng := "=SUM(A1:BL64)"
	c := core.CellInput{RowID: sheet.Rows[0].ID, ColumnID: sheet.Columns[64].ID, Input: rng}
	if err = apply(1, core.SheetPatch{Cells: []core.CellInput{c}}); err != nil {
		t.Fatal(err)
	}
	if err = apply(2, core.SheetPatch{Axes: []core.AxisEdit{{Action: "insert", Axis: "row", ID: newID(), Index: 2}}}); err == nil {
		t.Fatal("structural edit expanded range past 4096")
	}
	// Alter only a derived cost in this disposable database. A structurally
	// identical archive still must fail semantic verification.
	if _, err = s.db.Exec("UPDATE sheet_dependencies SET cost=1"); err != nil {
		t.Fatal(err)
	}
	con, err := s.db.Conn(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err = validateCalculationArchive(ctx, con); !errors.Is(err, core.ErrArchive) {
		t.Fatal("tampered index", err)
	}
	con.Close()
	if _, err = s.db.Exec("UPDATE sheet_dependencies SET cost=4096"); err != nil {
		t.Fatal(err)
	}
	var many []core.CellInput
	for _, row := range sheet.Rows[1:25] {
		v := c
		v.RowID = row.ID
		many = append(many, v)
	}
	if err = apply(2, core.SheetPatch{Cells: many}); err == nil {
		t.Fatal("accepted over 100000 Focus edges")
	}
	var count int
	if err = s.db.QueryRow("SELECT count(*) FROM sheet_cells").Scan(&count); err != nil || count != 1 {
		t.Fatal("partial patch", count, err)
	}
	if err = apply(2, core.SheetPatch{Cells: []core.CellInput{{RowID: c.RowID, ColumnID: c.ColumnID, Input: "=BAD", Sources: map[string]core.Binding{"BAD": {Kind: "sheet", ElementID: newID(), RowID: c.RowID, ColumnID: c.ColumnID}}}}}); err == nil {
		t.Fatal("new foreign source")
	}
}
func TestReferenceCopyAxesAndDisplay(t *testing.T) {
	e := core.Element{ID: "sheet", Sheet: &core.SheetInfo{Rows: []core.Axis{{ID: "r1"}, {ID: "r2"}, {ID: "r3"}}, Columns: []core.Axis{{ID: "c1"}, {ID: "c2"}, {ID: "c3"}}}}
	src := savedCell{CellInput: core.CellInput{Input: "=A1+$A1+A$1+$A$1"}}
	bindCell(e, &src)
	v, err := translateTo(e, e, src, 1, 1)
	if err != nil || v.Input != "=B2+$A2+B$1+$A$1" {
		t.Fatal(v, err)
	}
	e.Sheet.Rows[1], e.Sheet.Rows[0] = e.Sheet.Rows[0], e.Sheet.Rows[1]
	display, _ := formulaDisplay(e, src)
	if display != "=A2+$A2+A$2+$A$2" {
		t.Fatal(display)
	}
	e.Sheet.Rows = e.Sheet.Rows[:1]
	display, _ = formulaDisplay(e, src)
	if !strings.Contains(display, "_MISSING_") {
		t.Fatal(display)
	}
}

func TestCrossSheetCopyAndOversizeTranslation(t *testing.T) {
	ctx := context.Background()
	s, owner, err := Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	m := core.NewMenu(owner, s)
	_, err = m.CreateProject(ctx, "Copy")
	if err != nil {
		t.Fatal(err)
	}
	scope, _ := inkRecoveryScope(t, ctx, m)
	size := core.TableDimensions{RowCount: 10, ColumnCount: 2}
	r, err := m.CreateFocus(ctx, scope, core.FocusCreation{Revision: 1, RequestID: testRequestID, InitialType: core.SheetType, TableDimensions: size})
	if err != nil {
		t.Fatal(err)
	}
	d, err := m.FocusDetail(ctx, scope, r.FocusID)
	if err != nil {
		t.Fatal(err)
	}
	d, err = m.ChangeElements(ctx, scope, core.ElementChange{FocusID: r.FocusID, Revision: d.Focus.Revision, Action: "create", Type: core.SheetType, TableDimensions: size})
	if err != nil {
		t.Fatal(err)
	}
	a, b := d.Elements[0], d.Elements[1]
	write := func(e core.Element, rev int64, p core.SheetPatch) error {
		_, err := m.Computation(ctx, scope, "sheet", core.CalcRequest{FocusID: r.FocusID, ElementID: e.ID, ContentRevision: rev, Patch: &p})
		return err
	}
	original := core.CellInput{RowID: a.Sheet.Rows[0].ID, ColumnID: a.Sheet.Columns[0].ID, Input: "=B1+$B$1"}
	if err = write(a, 1, core.SheetPatch{Cells: []core.CellInput{original}}); err != nil {
		t.Fatal(err)
	}
	cp := core.CellCopy{SourceElementID: a.ID, SourceRevision: 1, SourceRow: original.RowID, SourceColumn: original.ColumnID, RowID: b.Sheet.Rows[1].ID, ColumnID: b.Sheet.Columns[0].ID}
	if err = write(b, 1, core.SheetPatch{Copies: []core.CellCopy{cp}}); !errors.Is(err, core.ErrConflict) {
		t.Fatal(err)
	}
	cp.SourceRevision++
	if err = write(b, 1, core.SheetPatch{Copies: []core.CellCopy{cp}, Cells: []core.CellInput{{RowID: b.Sheet.Rows[1].ID, ColumnID: b.Sheet.Columns[1].ID, Input: "2"}, {RowID: b.Sheet.Rows[0].ID, ColumnID: b.Sheet.Columns[1].ID, Input: "3"}}}); err != nil {
		t.Fatal(err)
	}
	page, err := m.Computation(ctx, scope, "sheet-page", core.CalcRequest{FocusID: r.FocusID, ElementID: b.ID, Row: 1, Rows: 1, Columns: 1})
	if err != nil || page.(core.Page).Cells[0].Value != calc.Number(5) {
		t.Fatal(err, page)
	}
	original.Input = "=" + strings.Repeat(" ", 4093) + "A9"
	if err = write(a, 2, core.SheetPatch{Cells: []core.CellInput{original}}); err != nil {
		t.Fatal(err)
	}
	cp.SourceRevision = 3
	if err = write(b, 2, core.SheetPatch{Copies: []core.CellCopy{cp}}); !errors.Is(err, core.ErrCalculationBudget) {
		t.Fatal("translated formula overflow", err)
	}
}

func TestChartGenesisSourceAndReceipt(t *testing.T) {
	ctx := context.Background()
	s, owner, err := Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	m := core.NewMenu(owner, s)
	add := func(in core.SourceCommand) core.NativeSource {
		t.Helper()
		rows, err := m.ChangeSource(ctx, in)
		if err != nil {
			t.Fatal(err)
		}
		for _, r := range rows {
			if r.Kind == in.Action && r.Name == in.Name {
				return r
			}
		}
		t.Fatal("source missing")
		return core.NativeSource{}
	}
	domain := add(core.SourceCommand{Action: "domain", Name: "Points"})
	item := add(core.SourceCommand{Action: "entity", Domain: domain.ID, Name: "Sample"})
	one, three := "1", "3"
	x := add(core.SourceCommand{Action: "attribute", ParentID: item.ID, Name: "X", Value: &one, ValueType: "integer"})
	y := add(core.SourceCommand{Action: "attribute", ParentID: item.ID, Name: "Y", Value: &three, ValueType: "decimal"})
	_, err = m.CreateProject(ctx, "Scatter")
	if err != nil {
		t.Fatal(err)
	}
	scope, _ := inkRecoveryScope(t, ctx, m)
	binding := func(id string) []core.Binding {
		return []core.Binding{{Kind: "entity", EntityID: item.ID, AttributeID: id}}
	}
	ch := &core.Chart{Type: "scatter", Series: []core.ChartSeries{{Label: "Point", Entities: binding(y.ID)}}}
	g := core.FocusCreation{InitialType: core.ChartType, Revision: 1, RequestID: testRequestID, Chart: ch}
	if _, err = m.CreateFocus(ctx, scope, g); err == nil {
		t.Fatal("incomplete scatter published")
	}
	ch.Series[0].XEntities = binding(x.ID)
	receipt, err := m.CreateFocus(ctx, scope, g)
	if err != nil {
		t.Fatal(err)
	}
	repeat, err := m.CreateFocus(ctx, scope, g)
	if err != nil || receipt != repeat {
		t.Fatal("receipt", err)
	}
	got, err := m.Computation(ctx, scope, "chart-projection", core.CalcRequest{FocusID: receipt.FocusID, ElementID: receipt.ElementID})
	if err != nil {
		t.Fatal(err)
	}
	p := got.(core.Projection)
	point := p.Series[0].Points[0]
	if p.Error != "" || point.X == nil || point.Y == nil || *point.X != 1 || *point.Y != 3 {
		t.Fatal(p)
	}
}

func TestArchiveAttributeBindingOwnership(t *testing.T) {
	ctx := context.Background()
	store, _, err := Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	conn, err := store.db.Conn(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	owner, other, attribute := newID(), newID(), newID()
	_, err = conn.ExecContext(ctx, `INSERT INTO native_sources(id,kind,parent_id,name) VALUES
		(?,'entity',NULL,'owner'),(?,'entity',NULL,'other'),(?,'attribute',?,'attribute')`, owner, other, attribute, owner)
	if err != nil {
		t.Fatal(err)
	}
	binding := core.Binding{Kind: "entity", EntityID: owner, AttributeID: attribute}
	check := func(want bool) {
		t.Helper()
		if got := archiveBinding(ctx, conn, binding, ""); got != want {
			t.Fatalf("archiveBinding(%+v) = %v, want %v", binding, got, want)
		}
	}
	check(true)
	binding.EntityID = other
	check(false)
	binding.EntityID = owner
	if _, err := conn.ExecContext(ctx, "UPDATE native_sources SET parent_id=NULL WHERE id=?", attribute); err != nil {
		t.Fatal(err)
	}
	check(false)
	if _, err := conn.ExecContext(ctx, "UPDATE native_sources SET deleted=1,name='' WHERE id=?", attribute); err != nil {
		t.Fatal(err)
	}
	check(true)
	binding.AttributeID = other
	check(false)
}
