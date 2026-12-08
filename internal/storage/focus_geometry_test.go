package storage

import (
	"context"
	"errors"
	"testing"

	"portfolio/internal/core"
)

func TestFocusGeometryAndLayers(t *testing.T) {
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
	enter := func() core.FocusScope {
		t.Helper()
		before, err := m.Projects(ctx)
		if err != nil {
			t.Fatal(err)
		}
		env := before.Environment
		if env.ProjectID == "" {
			env, err = m.LaunchProject(ctx, project.ID, before.Projects[0].Revision, env.Revision)
		}
		if err != nil {
			t.Fatal(err)
		}
		snap, err := m.Projects(ctx)
		if err != nil {
			t.Fatal(err)
		}
		return core.FocusScope{ProjectID: project.ID, WorkspaceID: snap.Workspaces.Selected, WorkspaceRevision: snap.Workspaces.Revision, EnvironmentRevision: env.Revision}
	}
	scope := enter()
	var ids []string
	for i, key := range []string{"b0256e88-e4cd-4b93-b91d-d8331ab4aa00", "b0256e88-e4cd-4b93-b91d-d8331ab4aa01", "b0256e88-e4cd-4b93-b91d-d8331ab4aa02"} {
		r, err := m.CreateFocus(ctx, scope, core.FocusCreation{RequestID: key, Revision: int64(i + 1)})
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, r.FocusID)
	}
	remove := core.FocusChange{Action: "delete", FocusID: ids[1], Revision: 1, CompositionRevision: 4, ElementCount: 0, Confirmation: ids[0]}
	if _, err = m.ChangeFocus(ctx, scope, remove); !errors.Is(err, core.ErrFocus) {
		t.Fatal(err)
	}
	remove.Confirmation = ids[1]
	if _, err = m.ChangeFocus(ctx, scope, remove); err != nil {
		t.Fatal(err)
	}
	change := core.FocusChange{Action: "rectangle", FocusID: ids[0], Revision: 1, Rect: core.Rect{X: 7, Y: 984, Width: 160, Height: 96}}
	before, err := m.FocusDetail(ctx, scope, ids[0])
	if err != nil {
		t.Fatal(err)
	}
	for _, rect := range []core.Rect{{X: -1, Width: 160, Height: 96}, {Width: 159, Height: 96}, {Width: 160, Height: 95}, {Y: 985, Width: 160, Height: 96}, {X: core.MaxViewportX + 1, Width: 160, Height: 96}, {X: 1, Width: 1<<53 - 1, Height: 96}, {Width: 160, Y: 1 << 62, Height: 1 << 62}} {
		bad := change
		bad.Rect = rect
		if _, err = m.ChangeFocus(ctx, scope, bad); !errors.Is(err, core.ErrFocus) {
			t.Fatal(rect, err)
		}
	}
	set, err := m.ChangeFocus(ctx, scope, change)
	if err != nil || set.Revision != 5 || set.Entries[0].Revision != 2 || set.Entries[1].Revision != 1 {
		t.Fatal(set, err)
	}
	if _, err = m.ChangeFocus(ctx, scope, change); !errors.Is(err, core.ErrConflict) {
		t.Fatal(err)
	}
	change.Revision = 2
	same, err := m.ChangeFocus(ctx, scope, change)
	if err != nil || same.Entries[0] != set.Entries[0] {
		t.Fatal(same, err)
	}
	move := core.FocusChange{Action: "layer", FocusID: ids[0], CompositionRevision: 5, Step: -1}
	if _, err = m.ChangeFocus(ctx, scope, move); !errors.Is(err, core.ErrFocus) {
		t.Fatal(err)
	}
	move.Step = 1
	// Aborting the second update must restore both positions and the revision.
	if _, err = s.db.Exec("CREATE TRIGGER reject_swap BEFORE UPDATE OF position ON focuses WHEN NEW.position=0 BEGIN SELECT RAISE(ABORT,'test');END"); err != nil {
		t.Fatal(err)
	}
	if _, err = m.ChangeFocus(ctx, scope, move); err == nil {
		t.Fatal("expected rollback")
	}
	if _, err = s.db.Exec("DROP TRIGGER reject_swap"); err != nil {
		t.Fatal(err)
	}
	sorted, err := m.ChangeFocus(ctx, scope, move)
	if err != nil || sorted.Revision != 6 || sorted.Entries[1] != set.Entries[0] || sorted.Entries[0] != set.Entries[1] {
		t.Fatal(sorted, err)
	}
	if _, err = m.ChangeFocus(ctx, scope, move); !errors.Is(err, core.ErrConflict) {
		t.Fatal(err)
	}
	move.CompositionRevision = 6
	move.Step = -1
	if _, err = m.ChangeFocus(ctx, scope, move); err != nil {
		t.Fatal(err)
	}
	name := core.FocusChange{Action: "rename", FocusID: ids[0], Revision: 2, Name: "Later"}
	if _, err = m.ChangeFocus(ctx, scope, name); err != nil {
		t.Fatal(err)
	}
	name.Revision = 3
	name.Name = ""
	if _, err = m.ChangeFocus(ctx, scope, name); err != nil {
		t.Fatal(err)
	}
	if err = s.Close(); err != nil {
		t.Fatal(err)
	}
	s, owner, err = Open(ctx, home)
	if err != nil {
		t.Fatal(err)
	}
	m = core.NewMenu(owner, s)
	scope = enter()
	final, err := m.FocusDetail(ctx, scope, ids[0])
	if err != nil || final.Focus.Rect != change.Rect || final.Focus.Name != "" || final.Focus.Revision != 4 || final.Revision != 7 || final.Elements[0] != before.Elements[0] {
		t.Fatal(final, err)
	}
	set, err = m.Composition(ctx, scope)
	if err != nil || len(set.Entries) != 2 || set.Entries[0].ID != ids[0] || set.Entries[1].ID != ids[2] {
		t.Fatal(set, err)
	}
}
