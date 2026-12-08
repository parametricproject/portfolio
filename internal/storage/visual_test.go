package storage

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"portfolio/internal/core"
	"reflect"
	"testing"
	"time"
)

func TestVisualCompositionRecovery(t *testing.T) {
	var pngSource bytes.Buffer
	if err := png.Encode(&pngSource, image.NewNRGBA(image.Rect(0, 0, 32, 16))); err != nil {
		t.Fatal(err)
	}
	webpSource, err := os.ReadFile("../raster/testdata/oriented-alpha.webp")
	if err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		name string
		data []byte
	}{{"original.png", pngSource.Bytes()}, {"oriented.webp", webpSource}} {
		t.Run(test.name, func(t *testing.T) { testVisualCompositionRecovery(t, test.name, test.data) })
	}
}

func testVisualCompositionRecovery(t *testing.T, filename string, original []byte) {
	ctx := context.Background()
	s, owner, err := Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	m := core.NewMenu(owner, s)
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	file, err := m.ImportMedia(ctx, filename, "", bytes.NewReader(original))
	check(err)
	p, err := m.CreateProject(ctx, "Diagram")
	check(err)
	snap, err := m.Projects(ctx)
	check(err)
	scope := core.FocusScope{ProjectID: p.ID, WorkspaceID: snap.Workspaces.Selected, EnvironmentRevision: snap.Environment.Revision, WorkspaceRevision: snap.Workspaces.Revision}
	rect := core.Rect{X: 17, Y: 33, Width: 160, Height: 80}
	im := core.ImageContent{SourceID: file.ID, Crop: core.Crop{Width: 1, Height: 1}, Fit: "contain", Opacity: 1, Aspect: true}
	g := core.FocusCreation{InitialType: core.ImageType, InitialRect: &rect, RequestID: testRequestID, Revision: 1, Visual: core.Visual{Image: &im}}
	bad := g
	bad.Image = &core.ImageContent{}
	if _, err = m.CreateFocus(ctx, scope, bad); err == nil {
		t.Fatal("published invalid Genesis")
	}
	receipt, err := m.CreateFocus(ctx, scope, g)
	check(err)
	d, err := m.FocusDetail(ctx, scope, receipt.FocusID)
	check(err)
	mutate := func(cmd core.ElementChange) {
		t.Helper()
		cmd.FocusID = d.Focus.ID
		cmd.Revision = d.Focus.Revision
		d, err = m.ChangeElements(ctx, scope, cmd)
		check(err)
	}
	crop := im
	crop.Crop = core.Crop{X: .25, Y: .25, Width: .5, Height: .5}
	mutate(core.ElementChange{Action: "create", Type: core.ImageType, Rect: rect, Visual: core.Visual{Image: &crop}})
	for _, kind := range []string{core.TextType, core.ListType, core.MilestoneType, core.TableType, core.KanbanType, core.SheetType, core.ChartType} {
		mutate(core.ElementChange{Action: "create", Type: kind})
	}
	start := core.DrawAnchor{TargetID: receipt.ElementID, Point: core.Point{X: 1, Y: .5}}
	line := core.DrawContent{Kind: "arrow", Points: []core.Point{{}, {X: 1, Y: 1}}, Start: &start, End: &core.DrawAnchor{TargetID: d.Elements[2].ID}, Stroke: "#112233", Opacity: .5, Width: 3}
	mutate(core.ElementChange{Action: "create", Type: core.DrawType, Rect: rect, Visual: core.Visual{Draw: &line}})
	connector := d.Elements[len(d.Elements)-1].ID
	mutate(core.ElementChange{Action: "rotate", IDs: []string{receipt.ElementID}, Degrees: 90})
	// Move connector behind its target. Clone remapping is independent of stack order.
	for d.Elements[0].ID != connector {
		mutate(core.ElementChange{Action: "layer", IDs: []string{connector}, Step: -1})
	}
	mutate(core.ElementChange{Action: "duplicate", IDs: []string{connector, receipt.ElementID}})
	clone, target := d.Elements[len(d.Elements)-2], d.Elements[len(d.Elements)-1]
	if clone.Draw == nil || clone.Draw.Start.TargetID != target.ID || clone.Draw.End.TargetID != line.End.TargetID {
		t.Fatal("clone anchors")
	}
	mutate(core.ElementChange{Action: "lock", IDs: []string{connector}})
	var sheet, chart core.Element
	for _, e := range d.Elements {
		switch e.Type {
		case core.SheetType:
			sheet = e
		case core.ChartType:
			chart = e
		}
	}
	cell := core.CellInput{RowID: sheet.Sheet.Rows[0].ID, ColumnID: sheet.Sheet.Columns[0].ID, Input: "=SUM(2,3)"}
	save, err := m.Computation(ctx, scope, "sheet", core.CalcRequest{FocusID: d.Focus.ID, ElementID: sheet.ID, ContentRevision: sheet.ContentRevision, Patch: &core.SheetPatch{Cells: []core.CellInput{cell}}})
	check(err)
	d = save.(core.FocusDetail)
	chartRequest := core.CalcRequest{FocusID: d.Focus.ID, ElementID: chart.ID, ContentRevision: chart.ContentRevision, Chart: &core.Chart{Type: "bar", Series: []core.ChartSeries{{Label: "Live", Source: &core.Binding{Kind: "sheet", ElementID: sheet.ID, RowID: cell.RowID, ColumnID: cell.ColumnID}}}}}
	save, err = m.Computation(ctx, scope, "chart", chartRequest)
	check(err)
	d = save.(core.FocusDetail)
	// Exercise all nine Tasks on temporary duplicates of every native kind.
	// The original identities and the authoritative image/chart sources survive.
	var selected []string
	covered := map[string]bool{}
	for _, e := range d.Elements {
		if !e.Locked && !covered[e.Type] {
			covered[e.Type] = true
			selected = append(selected, e.ID)
		}
	}
	if len(selected) != 9 {
		t.Fatal("missing native workbench", covered)
	}
	before := len(d.Elements)
	mutate(core.ElementChange{Action: "duplicate", IDs: selected})
	var copies []string
	for _, e := range d.Elements[before:] {
		copies = append(copies, e.ID)
		rect := e.Rect
		rect.Width += 2
		rect.Height += 3
		mutate(core.ElementChange{Action: "resize", IDs: []string{e.ID}, Rect: rect})
		mutate(core.ElementChange{Action: "rotate", IDs: []string{e.ID}, Degrees: 15})
	}
	mutate(core.ElementChange{Action: "layer", IDs: copies, Step: -1})
	mutate(core.ElementChange{Action: "align", IDs: copies, Edge: "left"})
	mutate(core.ElementChange{Action: "group", IDs: copies})
	mutate(core.ElementChange{Action: "move", IDs: copies[:1], DX: 11, DY: 9})
	mutate(core.ElementChange{Action: "lock", IDs: copies[:1]})
	mutate(core.ElementChange{Action: "unlock", IDs: copies[:1]})
	mutate(core.ElementChange{Action: "ungroup", IDs: copies[:1]})
	mutate(core.ElementChange{Action: "delete", IDs: copies, ConfirmedCount: len(copies)})
	if len(d.Elements) != before {
		t.Fatal("failed to preserve original composition")
	}
	mutate(core.ElementChange{Action: "group", IDs: []string{sheet.ID, chart.ID}})
	mutate(core.ElementChange{Action: "move", IDs: []string{sheet.ID}, DX: 10, DY: 12})
	mutate(core.ElementChange{Action: "lock", IDs: []string{sheet.ID}})
	ink, err := m.WorkspaceInk(ctx, scope)
	check(err)
	ink = recoveryInkDraw(t, ctx, m, scope, ink, 24, "#334455")
	ink = recoveryInkDraw(t, ctx, m, scope, ink, 75, "#223344")
	ink = recoveryInkChange(t, ctx, m, scope, ink, core.InkChange{Action: "undo"})
	due := int64(1234567890)
	check(m.ChangeReminder(ctx, core.ReminderChange{Action: "create", Title: "Review chart", Due: &due}))
	delivered, err := m.NotifyDue(ctx, time.Unix(due+1, 0))
	check(err)
	if delivered != 1 {
		t.Fatal("expected one original reminder delivery", delivered)
	}
	var archive bytes.Buffer
	check(m.ExportProfile(ctx, &archive))
	other, active, err := Open(ctx, t.TempDir())
	check(err)
	defer other.Close()
	preview, err := other.InspectProfile(ctx, active, bytes.NewReader(archive.Bytes()))
	check(err)
	check(other.RestoreProfile(ctx, active, preview.Ticket, ""))
	_, err = other.Switch(ctx, owner)
	check(err)
	restored, err := other.FocusDetail(ctx, owner, scope, d.Focus.ID)
	check(err)
	if !reflect.DeepEqual(restored, d) {
		t.Fatal("lost nine-type composition")
	}
	restoredInk, err := other.WorkspaceInk(ctx, owner, scope)
	check(err)
	if !reflect.DeepEqual(ink, restoredInk) || !restoredInk.CanRedo {
		t.Fatal("lost Whiteboard history in nine-workbench archive")
	}
	restoredMenu := core.NewMenu(owner, other)
	delivered, err = restoredMenu.NotifyDue(ctx, time.Unix(due+2, 0))
	check(err)
	if delivered != 0 {
		t.Fatal("duplicate reminder after restore", delivered)
	}
	result, err := other.Computation(ctx, owner, scope, "chart-projection", chartRequest)
	check(err)
	if points := result.(core.Projection).Series[0].Points; len(points) != 1 || points[0].Y == nil || *points[0].Y != 5 {
		t.Fatal("recovered nine-type projection", result)
	}
	f, _, err := other.OpenMedia(ctx, owner, file.ID)
	check(err)
	recovered, err := io.ReadAll(f)
	f.Close()
	check(err)
	if !bytes.Equal(recovered, original) {
		t.Fatal("managed image changed")
	}
	mutate(core.ElementChange{Action: "delete", IDs: []string{receipt.ElementID}, ConfirmedCount: 1})
	detached := d.Elements[0]
	if !detached.Locked || detached.Draw.Start != nil || detached.Draw.Points[0] != (core.Point{X: .5, Y: 1.5}) {
		t.Fatal("incorrect detached rotated endpoint", detached.Draw)
	}
	replay, err := m.CreateFocus(ctx, scope, g)
	check(err)
	if replay != receipt {
		t.Fatal("historical receipt")
	}
	foreign := line
	foreign.Start = &core.DrawAnchor{TargetID: newID()}
	_, err = m.ChangeElements(ctx, scope, core.ElementChange{FocusID: d.Focus.ID, Revision: d.Focus.Revision, Action: "create", Type: core.DrawType, Rect: rect, Visual: core.Visual{Draw: &foreign}})
	if err == nil {
		t.Fatal("foreign accepted")
	}
	if _, err = m.ChangeSource(ctx, core.SourceCommand{Action: "delete", ID: file.ID, Revision: 1, Confirm: true}); !errors.Is(err, core.ErrSourceUsed) {
		t.Fatal(err)
	}
}
func TestStagedMediaReplayAndCapacity(t *testing.T) {
	ctx := context.Background()
	s, id, err := Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	b := bytes.Repeat([]byte{7}, (2<<20)+1)
	if _, err = s.db.Exec(`CREATE TRIGGER reject_media BEFORE INSERT ON native_sources BEGIN SELECT RAISE(ABORT,'test');END`); err != nil {
		t.Fatal(err)
	}
	if _, err = s.ImportMedia(ctx, id, "staged", "", bytes.NewReader(b)); err == nil {
		t.Fatal("expected publication failure")
	}
	var key string
	if err = s.db.QueryRow("SELECT id FROM media_pending").Scan(&key); err != nil {
		t.Fatal(err)
	}
	if _, err = s.db.Exec("DROP TRIGGER reject_media"); err != nil {
		t.Fatal(err)
	}
	incomplete := newID()
	if _, err = s.db.Exec("INSERT INTO media_pending(id,name,parent) VALUES(?,'partial','')", incomplete); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(s.root, id, "managed", "objects", incomplete+".upload")
	if err = os.WriteFile(path, b[:25], 0600); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err = recoverMedia(ctx, s.db, s.root, id); err != nil {
			t.Fatal(err)
		}
	}
	if _, err = os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
	f, item, err := s.OpenMedia(ctx, id, key)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if item.Size != int64(len(b)) {
		t.Fatal(item)
	}
	if _, _, err = s.OpenMedia(ctx, newID(), key); err == nil {
		t.Fatal("foreign profile")
	}
	if _, err = s.ImportMedia(ctx, id, "oversize", "", io.LimitReader(zeroReader{}, core.ManagedLimit+1)); !errors.Is(err, core.ErrCapacity) {
		t.Fatal(err)
	}
}

type zeroReader struct{}

func (zeroReader) Read(b []byte) (int, error) { clear(b); return len(b), nil }
