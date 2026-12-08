package storage

import (
	"context"
	"errors"
	"portfolio/internal/core"
	"reflect"
	"testing"
)

func TestElementTasksPersistenceAndGenesisHistory(t *testing.T) {
	ctx := context.Background()
	home := t.TempDir()
	s, owner, err := Open(ctx, home)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { s.Close() }()
	m := core.NewMenu(owner, s)
	project, err := m.CreateProject(ctx, "Composition")
	if err != nil {
		t.Fatal(err)
	}
	snap, err := m.Projects(ctx)
	if err != nil {
		t.Fatal(err)
	}
	scope := core.FocusScope{ProjectID: project.ID, WorkspaceID: snap.Workspaces.Selected, EnvironmentRevision: snap.Environment.Revision, WorkspaceRevision: snap.Workspaces.Revision}
	g, err := m.CreateFocus(ctx, scope, core.FocusCreation{Revision: 1, RequestID: testRequestID, Body: "Original"})
	if err != nil {
		t.Fatal(err)
	}
	d, err := m.FocusDetail(ctx, scope, g.FocusID)
	if err != nil {
		t.Fatal(err)
	}
	original := d.Focus
	apply := func(cmd core.ElementChange, want error) {
		t.Helper()
		cmd.FocusID = g.FocusID
		cmd.Revision = d.Focus.Revision
		fresh, e := m.ChangeElements(ctx, scope, cmd)
		if !errors.Is(e, want) {
			t.Fatalf("%s: %v, want %v", cmd.Action, e, want)
		}
		if e == nil {
			d = fresh
		} else {
			live, e := m.FocusDetail(ctx, scope, g.FocusID)
			if e != nil || !reflect.DeepEqual(live, d) {
				t.Fatal("failed operation changed composition", live, e)
			}
		}
		if d.Focus.Rect != original.Rect || d.Revision != 2 {
			t.Fatal("external geometry or stacking changed", d)
		}
	}
	apply(core.ElementChange{Action: "create", Type: "wb08.text", X: -180, Y: 520}, nil)
	second := d.Elements[1].ID
	ids := []string{second}
	first := []string{g.ElementID}
	both := []string{g.ElementID, second}
	apply(core.ElementChange{Action: "resize", IDs: ids, Rect: core.Rect{X: -180, Y: 520, Width: 120, Height: 60}}, nil)
	apply(core.ElementChange{Action: "rotate", IDs: ids, Degrees: 90}, nil)
	apply(core.ElementChange{Action: "align", IDs: both, Edge: "left"}, nil)
	if d.Elements[0].Rect.X != -150 || d.Elements[1].Rect.X != -180 || d.Elements[1].Rotation != 90 {
		t.Fatalf("rotated alignment %+v", d.Elements[1])
	}
	apply(core.ElementChange{Action: "layer", IDs: ids, Step: -1}, nil)
	if d.Elements[0].ID != second {
		t.Fatal("wrong layer")
	}
	apply(core.ElementChange{Action: "group", IDs: both}, nil)
	group := d.Elements[0].GroupID
	if group == "" || d.Elements[1].GroupID != group {
		t.Fatal(d)
	}
	apply(core.ElementChange{Action: "move", IDs: ids, DX: 27, DY: -31}, nil)
	if d.Elements[0].Rect.X != -153 || d.Elements[1].Rect.X != -123 {
		t.Fatal("group move", d)
	}
	apply(core.ElementChange{Action: "delete", IDs: first, ConfirmedCount: 1}, core.ErrFocus)
	apply(core.ElementChange{Action: "lock", IDs: ids}, nil)
	apply(core.ElementChange{Action: "move", IDs: first, DX: 1}, core.ErrFocus)
	if _, e := m.EditText(ctx, scope, core.TextChange{FocusID: g.FocusID, ElementID: g.ElementID, ContentRevision: 1, Body: "lost"}); !errors.Is(e, core.ErrFocus) {
		t.Fatal(e)
	}
	if err = s.Close(); err != nil {
		t.Fatal(err)
	}
	s, owner, err = Open(ctx, home)
	if err != nil {
		t.Fatal(err)
	}
	m = core.NewMenu(owner, s)
	snap, err = m.Projects(ctx)
	if err != nil {
		t.Fatal(err)
	}
	env, err := m.LaunchProject(ctx, project.ID, snap.Projects[0].Revision, snap.Environment.Revision)
	if err != nil {
		t.Fatal(err)
	}
	scope.EnvironmentRevision = env.Revision
	again, err := m.FocusDetail(ctx, scope, g.FocusID)
	if err != nil || !reflect.DeepEqual(again, d) {
		t.Fatal(again, err)
	}
	apply(core.ElementChange{Action: "unlock", IDs: first}, nil)
	apply(core.ElementChange{Action: "duplicate", IDs: first}, nil)
	if len(d.Elements) != 4 || d.Elements[2].GroupID == group || d.Elements[2].GroupID != d.Elements[3].GroupID || d.Elements[3].Body != "Original" {
		t.Fatal(d)
	}
	apply(core.ElementChange{Action: "delete", IDs: first, ConfirmedCount: 1}, core.ErrFocus)
	apply(core.ElementChange{Action: "delete", IDs: first, ConfirmedCount: 2}, nil)
	copyID := d.Elements[0].ID
	apply(core.ElementChange{Action: "ungroup", IDs: []string{copyID}}, nil)
	if d.Elements[1].GroupID != "" || d.Elements[0].GroupID != "" {
		t.Fatal("ungroup", d)
	}
	apply(core.ElementChange{Action: "delete", IDs: []string{copyID}, ConfirmedCount: 1}, nil)
	apply(core.ElementChange{Action: "delete", IDs: []string{d.Elements[0].ID}, ConfirmedCount: 1}, nil)
	receipt, err := m.Receipt(ctx, scope, testRequestID)
	if err != nil || receipt != g {
		t.Fatal(receipt, err)
	}
	stale := core.ElementChange{FocusID: g.FocusID, Revision: 1, Action: "create", Type: "wb08.text"}
	if _, err = m.ChangeElements(ctx, scope, stale); !errors.Is(err, core.ErrConflict) {
		t.Fatal(err)
	}
	// Race two valid requests against the same acknowledged revision.
	stale.Revision = d.Focus.Revision
	results := make(chan error, 2)
	for i := 0; i < 2; i++ {
		go func() { _, e := m.ChangeElements(ctx, scope, stale); results <- e }()
	}
	a, b := <-results, <-results
	if !(a == nil && errors.Is(b, core.ErrConflict) || b == nil && errors.Is(a, core.ErrConflict)) {
		t.Fatal(a, b)
	}
	d, err = m.FocusDetail(ctx, scope, g.FocusID)
	if err != nil {
		t.Fatal(err)
	}
	sibling, err := m.CreateFocus(ctx, scope, core.FocusCreation{RequestID: "41863367-0df3-42b2-b684-4cef792331bb", Revision: d.Revision})
	if err != nil {
		t.Fatal(err)
	}
	child, err := m.ChangeElements(ctx, scope, core.ElementChange{Action: "create", FocusID: sibling.FocusID, Revision: 1, Type: core.TextType})
	if err != nil {
		t.Fatal(err)
	}
	attempt := core.ElementChange{Action: "delete", IDs: []string{child.Elements[0].ID}, ConfirmedCount: 1, FocusID: g.FocusID, Revision: d.Focus.Revision}
	if _, err = m.ChangeElements(ctx, scope, attempt); !errors.Is(err, core.ErrFocusMissing) {
		t.Fatal("foreign Element", err)
	}
	d, err = m.FocusDetail(ctx, scope, g.FocusID)
	if err != nil {
		t.Fatal(err)
	}
	// Fail the owner revision update after the child writes to prove rollback.
	if _, err = s.db.Exec("CREATE TRIGGER abort_task BEFORE UPDATE OF revision ON focuses BEGIN SELECT RAISE(ABORT,'rollback'); END"); err != nil {
		t.Fatal(err)
	}
	attempt.IDs = []string{d.Elements[0].ID}
	if _, err = m.ChangeElements(ctx, scope, attempt); err == nil {
		t.Fatal("partial deletion accepted")
	}
	after, err := m.FocusDetail(ctx, scope, g.FocusID)
	if err != nil || !reflect.DeepEqual(after, d) {
		t.Fatal("failed deletion", after, err)
	}
	if _, err = s.db.Exec("DROP TRIGGER abort_task"); err != nil {
		t.Fatal(err)
	}
	if _, err = m.ReturnFromProject(ctx, project.ID, scope.EnvironmentRevision, false); err != nil {
		t.Fatal(err)
	}
	other, err := m.Create(ctx, "Separate")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = m.Switch(ctx, other.ID); err != nil {
		t.Fatal(err)
	}
	if _, err = m.ChangeElements(ctx, scope, attempt); !errors.Is(err, core.ErrEnvironment) {
		t.Fatal("previous profile", err)
	}

}
