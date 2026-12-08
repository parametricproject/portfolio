package storage

import (
	"context"
	"reflect"
	"testing"

	"portfolio/internal/core"
)

func TestExpandedDetailReturnsOrderedOffCropElementsWithoutChangingWorkspace(t *testing.T) {
	ctx := context.Background()
	store, owner, err := Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	menu := core.NewMenu(owner, store)
	project, err := menu.CreateProject(ctx, "Viewing")
	if err != nil {
		t.Fatal(err)
	}
	env, err := menu.Projects(ctx)
	if err != nil {
		t.Fatal(err)
	}
	scope := core.FocusScope{ProjectID: project.ID, WorkspaceID: env.Workspaces.Selected, EnvironmentRevision: env.Environment.Revision, WorkspaceRevision: env.Workspaces.Revision}
	first, err := menu.CreateFocus(ctx, scope, core.FocusCreation{Revision: 1, RequestID: testRequestID, Body: "Front"})
	if err != nil {
		t.Fatal(err)
	}
	_, err = menu.CreateFocus(ctx, scope, core.FocusCreation{Revision: 2, RequestID: "41863367-0df3-42b2-b684-4cef792331bb", X: 600})
	if err != nil {
		t.Fatal(err)
	}
	// Seed a second native Element directly in the isolated installation because
	// creating extra Elements is outside the current consumer authoring scope.
	const backID = "019ace09-80a1-73f2-b1d3-2d002d65cabc"
	_, err = store.db.ExecContext(ctx, `INSERT INTO focus_elements
		(id,focus_id,type,x,y,width,height,position) VALUES(?,?,'wb08.text',-200,400,800,240,-1)`, backID, first.FocusID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = store.db.Exec("INSERT INTO element_text VALUES(?, 'Back','[]')", backID); err != nil {
		t.Fatal(err)
	}
	before, err := menu.Composition(ctx, scope)
	if err != nil {
		t.Fatal(err)
	}
	state, err := menu.Projects(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		detail, err := menu.FocusDetail(ctx, scope, first.FocusID)
		if err != nil {
			t.Fatal(err)
		}
		if detail.Focus != before.Entries[0] || detail.Revision != before.Revision || len(detail.Elements) != 2 {
			t.Fatalf("inconsistent detail: %+v", detail)
		}
		back, front := detail.Elements[0], detail.Elements[1]
		if back.ID != backID || back.Rect != (core.Rect{X: -200, Y: 400, Width: 800, Height: 240}) || back.Body != "Back" || front.ID != first.ElementID || front.Body != "Front" || front.Order <= back.Order {
			t.Fatalf("incorrect element composition: %+v", detail.Elements)
		}
	}
	after, err := menu.Composition(ctx, scope)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(before, after) {
		t.Fatal("detail read changed Workspace composition")
	}
	current, err := menu.Projects(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(state, current) {
		t.Fatal("detail read changed Project or Workspace state")
	}
}
