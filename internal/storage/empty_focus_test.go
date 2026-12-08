package storage

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	"portfolio/internal/core"
)

func TestTypedGenesisAndEmptyFocus(t *testing.T) {
	for _, kind := range []string{core.TextType, core.MilestoneType, core.ListType, core.KanbanType, core.TableType} {
		t.Run(kind, func(t *testing.T) {
			ctx := context.Background()
			s, id, err := Open(ctx, t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			defer s.Close()
			m := core.NewMenu(id, s)
			p, err := m.CreateProject(ctx, "New")
			if err != nil {
				t.Fatal(err)
			}
			snap, err := m.Projects(ctx)
			if err != nil {
				t.Fatal(err)
			}
			scope := core.FocusScope{ProjectID: p.ID, WorkspaceID: snap.Workspaces.Selected, WorkspaceRevision: snap.Workspaces.Revision, EnvironmentRevision: snap.Environment.Revision}
			g := core.FocusCreation{RequestID: testRequestID, Revision: 1, X: 123, Y: 276, InitialType: "empty"}
			if _, err = m.CreateFocus(ctx, scope, g); !errors.Is(err, core.ErrFocus) {
				t.Fatal("empty published", err)
			}
			g.InitialType = kind
			if kind == core.TableType {
				g.TableDimensions = core.TableDimensions{RowCount: 3, ColumnCount: 5}
			}
			r, err := m.CreateFocus(ctx, scope, g)
			if err != nil || !r.FirstInProject {
				t.Fatal(r, err)
			}
			d, err := m.FocusDetail(ctx, scope, r.FocusID)
			if err != nil || d.Focus.Rect.X != 0 || d.Focus.Rect.Y != 0 || len(d.Elements) != 1 || d.Elements[0].Type != kind || d.Elements[0].ID != r.ElementID {
				t.Fatal(d, err)
			}
			if kind == core.TableType {
				w := d.Elements[0].Structured
				if w == nil || len(w.Rows) != 3 || len(w.Columns) != 5 {
					t.Fatal(w)
				}
				diff := g
				diff.RowCount++
				if _, err = m.CreateFocus(ctx, scope, diff); !errors.Is(err, core.ErrRequestID) {
					t.Fatal("changed dimensions", err)
				}
			}
			d, err = m.ChangeElements(ctx, scope, core.ElementChange{FocusID: r.FocusID, Revision: d.Focus.Revision, Action: "delete", IDs: []string{r.ElementID}, ConfirmedCount: 1})
			if err != nil || d.Elements == nil || len(d.Elements) != 0 {
				t.Fatal(d, err)
			}
			replay, err := m.CreateFocus(ctx, scope, g)
			if err != nil || replay != r {
				t.Fatal("historical replay", replay, err)
			}
			next := g
			next.RequestID = "41863367-0df3-42b2-b684-4cef792331bb"
			next.Revision = d.Revision
			if _, err = m.CreateFocus(ctx, scope, next); !errors.Is(err, core.ErrFocus) {
				t.Fatal("repeated typed creation", err)
			}
			next.InitialType = "empty"
			next.TableDimensions = core.TableDimensions{}
			empty, err := m.CreateFocus(ctx, scope, next)
			if err != nil || empty.FirstInProject || empty.ElementID != "" {
				t.Fatal(empty, err)
			}
			table := core.ElementChange{Action: "create", FocusID: empty.FocusID, Revision: 1, Type: core.TableType, TableDimensions: core.TableDimensions{RowCount: 33, ColumnCount: 32}}
			if _, err = m.ChangeElements(ctx, scope, table); !errors.Is(err, core.ErrFocus) {
				t.Fatal(err)
			}
			table.RowCount = 32
			d, err = m.ChangeElements(ctx, scope, table)
			if err != nil || len(d.Elements) != 1 {
				t.Fatal(d, err)
			}
			w := d.Elements[0].Structured
			if len(w.Rows) != 32 || len(w.Columns) != 32 {
				t.Fatal("incorrect size")
			}
		})
	}
}

func TestPopulatedSchema16MigrationRollbackRetry(t *testing.T) {
	ctx := context.Background()
	db, err := openDB(filepath.Join(t.TempDir(), "profile.sqlite"), true)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err = initializeVersion(ctx, db, "owner", "Owner", true, 16); err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec(`BEGIN;
 INSERT INTO projects(id,profile_id,name,revision,created_at,modified_at) VALUES('p','owner','Project',2,'before','before');
 INSERT INTO workspaces(id,project_id,name,position,created_at,modified_at) VALUES('w','p','Workspace',0,'before','before');
 INSERT INTO focuses(id,workspace_id,first_element_id,name,x,y,width,height,position,created_at,modified_at,notifications) VALUES('f','w','text','Focus',7,9,480,320,0,'before','before',0);
 INSERT INTO focus_elements(id,focus_id,type,x,y,width,height,position) VALUES('text','f','wb08.text',1,2,30,40,0),('list','f','wb09.list',3,4,30,40,1),('table','f','wb03.table',5,6,30,40,2);
 INSERT INTO element_text VALUES('text','preserved','[]');
 INSERT INTO native_sources(id,kind,name) VALUES('source','domain','Domain');
 INSERT INTO element_references VALUES('text','source');
 INSERT INTO element_work VALUES('list','{}'),('table','{}');
 INSERT INTO structured_children VALUES('row','table');
 INSERT INTO work_schedule VALUES('list','item','2026-01-01','09:00',1);
 INSERT INTO work_occurrences VALUES('list','item',123,1);
 INSERT INTO work_delivery VALUES('list','item','2026-01-01','09:00');
 INSERT INTO genesis_receipts VALUES('w','key',X'AA','f','text',1);
 COMMIT;
 CREATE TRIGGER abort_restore BEFORE INSERT ON work_delivery BEGIN SELECT RAISE(ABORT,'migration test'); END;`)
	if err != nil {
		t.Fatal(err)
	}
	upgrade := func() error { return initialize(ctx, db, "owner", "Owner", false) }
	if err = upgrade(); err == nil {
		t.Fatal("injected failure ignored")
	}
	var v int
	if err = db.QueryRow("PRAGMA user_version").Scan(&v); err != nil || v != 16 {
		t.Fatal(v, err)
	}
	if _, err = db.Exec("DROP TRIGGER abort_restore"); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if err = upgrade(); err != nil {
			t.Fatal(err)
		}
	}
	for _, q := range []string{
		"SELECT count(*) FROM focuses WHERE id='f' AND x=7 AND y=9 AND notifications=0 AND modified_at='before'",
		"SELECT count(*) FROM focus_elements WHERE id='table' AND position=2",
		"SELECT count(*) FROM element_text WHERE body='preserved'",
		"SELECT count(*) FROM structured_children WHERE id='row'",
		"SELECT count(*) FROM work_occurrences WHERE anchor=123 AND advanced=1",
		"SELECT count(*) FROM work_delivery WHERE time='09:00'",
		"SELECT count(*) FROM work_schedule WHERE notified=1",
		"SELECT count(*) FROM element_references WHERE source_id='source'",
		"SELECT count(*) FROM genesis_receipts WHERE element_id='text' AND first_in_project=1",
		"SELECT NOT EXISTS(SELECT 1 FROM composition_tombstones)",
		"SELECT NOT EXISTS(SELECT 1 FROM pragma_foreign_key_check)",
	} {
		if err = db.QueryRow(q).Scan(&v); err != nil || v != 1 {
			t.Fatal(q, v, err)
		}
	}
}
