package storage

import (
	"context"
	"runtime"
	"strconv"

	"portfolio/internal/core"
	"testing"
)

// Each run uses a real disposable profile and reads its sparse cells in one
// transaction. Source seeding and filesystem initialization are outside timings.
func BenchmarkSpreadsheetRead(b *testing.B) {
	for _, name := range []string{"sparse", "dense", "deep", "cyclic", "fanout", "oversize-range"} {
		b.Run(name, func(b *testing.B) {
			ctx := context.Background()
			s, owner, err := Open(ctx, b.TempDir())
			if err != nil {
				b.Fatal(err)
			}
			defer s.Close()
			m := core.NewMenu(owner, s)
			p, err := m.CreateProject(ctx, "Benchmark")
			if err != nil {
				b.Fatal(err)
			}
			snap, err := m.Projects(ctx)
			if err != nil {
				b.Fatal(err)
			}
			scope := core.FocusScope{ProjectID: p.ID, WorkspaceID: snap.Workspaces.Selected, WorkspaceRevision: snap.Workspaces.Revision, EnvironmentRevision: snap.Environment.Revision}
			g, err := m.CreateFocus(ctx, scope, core.FocusCreation{RequestID: testRequestID, Revision: 1, InitialType: core.SheetType, TableDimensions: core.TableDimensions{RowCount: 4096, ColumnCount: 256}})
			if err != nil {
				b.Fatal(err)
			}
			d, err := m.FocusDetail(ctx, scope, g.FocusID)
			if err != nil {
				b.Fatal(err)
			}
			e := d.Elements[0]
			_, err = withComposition(ctx, s, owner, scope, func(c *compositionTx) (bool, error) {
				x := c.calculator(d)
				count := 1024
				if name == "dense" {
					count = 4096
				}
				if name == "sparse" || name == "oversize-range" {
					count = 1
				}
				for i := range count {
					r, col := i, 0
					v := "1"
					switch name {
					case "dense":
						r, col = i/64, i%64
					case "deep", "cyclic":
						if i+1 < count {
							v = "=A" + strconv.Itoa(i+2) + "+1"
						} else if name == "cyclic" {
							v = "=A1"
						}
					case "fanout":
						if i > 0 {
							v = "=A1+1"
						}
					case "oversize-range":
						v = "=SUM(A1:IV4096)"
					}
					cell := savedCell{CellInput: core.CellInput{RowID: e.Sheet.Rows[r].ID, ColumnID: e.Sheet.Columns[col].ID, Input: v}}
					bindCell(e, &cell)
					if err := x.storeCell(e.ID, cell); err != nil {
						return false, err
					}
				}
				return true, nil
			})
			if err != nil {
				b.Fatal(err)
			}
			h, w := 1, 1
			if name == "dense" || name == "sparse" {
				h, w = 64, 64
			}
			if name == "fanout" {
				h = 1024
			}
			req := core.CalcRequest{FocusID: g.FocusID, ElementID: g.ElementID, Rows: h, Columns: w}
			b.ReportAllocs()
			b.ResetTimer()
			for range b.N {
				v, err := m.Computation(ctx, scope, "sheet-page", req)
				if err != nil {
					b.Fatal(err)
				}
				page := v.(core.Page)
				if len(page.Cells) == 0 {
					b.Fatal("missing output")
				}
				first := page.Cells[0].Value
				if name == "deep" && first.Number != 1024 || name == "cyclic" && first.Text != "cycle" || name == "oversize-range" && first.Text != "budget" {
					b.Fatal(first)
				}
				runtime.KeepAlive(v)
			}
		})
	}
}
