package storage

import (
	"context"
	"errors"
	"strings"
	"testing"

	"portfolio/internal/core"
)

func TestNativeTextEditAtomicityAndRestart(t *testing.T) {
	ctx := context.Background()
	home := t.TempDir()
	s, owner, err := Open(ctx, home)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { s.Close() }()
	m := core.NewMenu(owner, s)
	p, err := m.CreateProject(ctx, "Writing")
	if err != nil {
		t.Fatal(err)
	}
	snap, err := m.Projects(ctx)
	if err != nil {
		t.Fatal(err)
	}
	scope := core.FocusScope{ProjectID: p.ID, WorkspaceID: snap.Workspaces.Selected, EnvironmentRevision: snap.Environment.Revision, WorkspaceRevision: snap.Workspaces.Revision}
	first, err := m.CreateFocus(ctx, scope, core.FocusCreation{Revision: 1, RequestID: testRequestID})
	if err != nil {
		t.Fatal(err)
	}
	second, err := m.CreateFocus(ctx, scope, core.FocusCreation{Revision: 2, RequestID: "41863367-0df3-42b2-b684-4cef792331bb"})
	if err != nil {
		t.Fatal(err)
	}
	in := core.TextChange{FocusID: first.FocusID, ElementID: first.ElementID, ContentRevision: 1, Body: "Δ\n\x00 literal"}
	wrong := in
	child, err := m.ChangeElements(ctx, scope, core.ElementChange{Action: "create", FocusID: second.FocusID, Revision: 1, Type: core.TextType})
	if err != nil {
		t.Fatal(err)
	}
	wrong.ElementID = child.Elements[0].ID
	if _, err = m.EditText(ctx, scope, wrong); !errors.Is(err, core.ErrFocusMissing) {
		t.Fatal(err)
	}
	wrong = in
	wrong.Body = strings.Repeat("Δ", 8193)
	if _, err = m.EditText(ctx, scope, wrong); !errors.Is(err, core.ErrFocus) {
		t.Fatal(err)
	}
	before, err := m.FocusDetail(ctx, scope, in.FocusID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.db.Exec("CREATE TRIGGER abort_edit BEFORE UPDATE ON focuses BEGIN SELECT RAISE(ABORT,'test rollback'); END"); err != nil {
		t.Fatal(err)
	}
	if _, err = m.EditText(ctx, scope, in); err == nil {
		t.Fatal("partial commit")
	}
	if _, err = s.db.Exec("DROP TRIGGER abort_edit"); err != nil {
		t.Fatal(err)
	}
	results := make(chan error, 2)
	for i := 0; i < 2; i++ {
		go func() { _, e := m.EditText(ctx, scope, in); results <- e }()
	}
	a, b := <-results, <-results
	if !(a == nil && errors.Is(b, core.ErrConflict) || b == nil && errors.Is(a, core.ErrConflict)) {
		t.Fatal(a, b)
	}
	in.ContentRevision++
	after, err := m.EditText(ctx, scope, in)
	if err != nil || after.Focus.Rect != before.Focus.Rect || after.Focus.Revision != 2 || after.Revision != before.Revision || after.Elements[0].Body != in.Body || after.Elements[0].ContentRevision != 2 {
		t.Fatal(after, err)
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
	env, err := m.LaunchProject(ctx, p.ID, snap.Projects[0].Revision, snap.Environment.Revision)
	if err != nil {
		t.Fatal(err)
	}
	scope.EnvironmentRevision = env.Revision
	again, err := m.FocusDetail(ctx, scope, in.FocusID)
	if err != nil || again.Focus != after.Focus || again.Elements[0] != after.Elements[0] {
		t.Fatal(again, err)
	}
	in.Body = ""
	cleared, err := m.EditText(ctx, scope, in)
	if err != nil || cleared.Elements[0].ID != first.ElementID || cleared.Elements[0].Body != "" || cleared.Elements[0].ContentRevision != 3 {
		t.Fatal(cleared, err)
	}
}
