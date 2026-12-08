package storage

import (
	"bytes"
	"context"
	"reflect"
	"testing"

	"portfolio/internal/core"
)

func TestWorkspaceInkRecoveryPreservesHistoryAndIsolation(t *testing.T) {
	ctx := context.Background()
	source, owner, err := Open(ctx, t.TempDir())
	mustInkRecovery(t, err)
	defer source.Close()
	menu := core.NewMenu(owner, source)
	project, err := menu.CreateProject(ctx, "Workspace drawing")
	mustInkRecovery(t, err)
	scope, snap := inkRecoveryScope(t, ctx, menu)
	initial, err := menu.WorkspaceInk(ctx, scope)
	mustInkRecovery(t, err)
	if initial.Revision != 1 || initial.CanUndo || initial.CanRedo || len(initial.Entries) != 0 {
		t.Fatal("wrong initial annotation layer", initial)
	}
	first := recoveryInkDraw(t, ctx, menu, scope, initial, 5, "#121212")
	snap, err = menu.Projects(ctx)
	mustInkRecovery(t, err)
	if len(snap.Projects) != 0 || snap.ActiveProject == nil || !snap.ActiveProject.Initiated {
		t.Fatal("a Workspace annotation published an initiated Project")
	}
	_, err = menu.CreateFocus(ctx, scope, core.FocusCreation{
		InitialType: core.TextType, RequestID: testRequestID, Revision: 1,
		Body: "Focus content belongs to its own composition",
	})
	mustInkRecovery(t, err)
	scope, snap = inkRecoveryScope(t, ctx, menu)
	if len(snap.Projects) != 1 || snap.ActiveProject.Initiated {
		t.Fatal("valid Focus Genesis did not publish the Project")
	}
	second := recoveryInkDraw(t, ctx, menu, scope, first, 45, "#334455")
	third := recoveryInkDraw(t, ctx, menu, scope, second, 85, "#556677")
	ids := []string{third.Entries[0].ID, third.Entries[2].ID}
	erased := recoveryInkChange(t, ctx, menu, scope, third, core.InkChange{Action: "erase", IDs: ids})
	if !reflect.DeepEqual(erased.Entries, third.Entries[1:2]) {
		t.Fatal("erase changed the retained annotation", erased.Entries)
	}
	archived := recoveryInkChange(t, ctx, menu, scope, erased, core.InkChange{Action: "undo"})
	if !archived.CanRedo || !archived.CanUndo || !reflect.DeepEqual(archived.Entries, third.Entries) {
		t.Fatal("undo did not restore original annotation identities and order", archived)
	}
	var archive bytes.Buffer
	mustInkRecovery(t, menu.ExportProfile(ctx, &archive))
	_, err = menu.ReturnFromProject(ctx, project.ID, scope.EnvironmentRevision, false)
	mustInkRecovery(t, err)
	if _, err = menu.WorkspaceInk(ctx, scope); err == nil {
		t.Fatal("the previous Workspace scope was accepted after return to System Menu")
	}

	destinationRoot := t.TempDir()
	destination, otherOwner, err := Open(ctx, destinationRoot)
	mustInkRecovery(t, err)
	t.Cleanup(func() { destination.Close() })
	preview, err := destination.InspectProfile(ctx, otherOwner, bytes.NewReader(archive.Bytes()))
	mustInkRecovery(t, err)
	if preview.ProfileID != owner || preview.Installed {
		t.Fatal("expected a separate restored profile", preview)
	}
	mustInkRecovery(t, destination.RestoreProfile(ctx, otherOwner, preview.Ticket, ""))
	foreign := core.NewMenu(otherOwner, destination)
	foreignCatalog, err := foreign.Projects(ctx)
	mustInkRecovery(t, err)
	if len(foreignCatalog.Projects) != 0 {
		t.Fatal("restored Project leaked into the other profile", foreignCatalog.Projects)
	}
	if _, err = foreign.LaunchProject(ctx, project.ID, snap.ActiveProject.Revision, foreignCatalog.Environment.Revision); err == nil {
		t.Fatal("foreign profile launched the restored Project")
	}
	if _, err = foreign.WorkspaceInk(ctx, scope); err == nil {
		t.Fatal("foreign profile read restored annotations")
	}

	_, err = destination.Switch(ctx, owner)
	mustInkRecovery(t, err)
	mustInkRecovery(t, destination.Close())
	reopened, ownerAfterRestart, err := Open(ctx, destinationRoot)
	mustInkRecovery(t, err)
	destination = reopened
	if ownerAfterRestart != owner {
		t.Fatal("restart changed the active restored profile", ownerAfterRestart)
	}
	restored, scope := launchInkRecoveryProject(t, ctx, destination, owner, project.ID)
	restoredInk, err := restored.WorkspaceInk(ctx, scope)
	mustInkRecovery(t, err)
	if !reflect.DeepEqual(restoredInk, archived) {
		t.Fatal("archive restore changed annotations or history", restoredInk, archived)
	}
	redone := recoveryInkChange(t, ctx, restored, scope, restoredInk, core.InkChange{Action: "redo"})
	if redone.CanRedo || !reflect.DeepEqual(redone.Entries, erased.Entries) {
		t.Fatal("archive lost the whole-gesture redo", redone)
	}
	undone := recoveryInkChange(t, ctx, restored, scope, redone, core.InkChange{Action: "undo"})
	retained := recoveryInkDraw(t, ctx, restored, scope, undone, 125, "#778899")
	if retained.CanRedo || len(retained.Entries) != 4 {
		t.Fatal("new work did not retire the old redo branch", retained)
	}
	_, err = restored.ReturnFromProject(ctx, project.ID, scope.EnvironmentRevision, false)
	mustInkRecovery(t, err)
	preview, err = destination.InspectProfile(ctx, owner, bytes.NewReader(archive.Bytes()))
	mustInkRecovery(t, err)
	if !preview.Installed {
		t.Fatal("replacement did not identify the restored profile", preview)
	}
	mustInkRecovery(t, destination.RestoreProfile(ctx, owner, preview.Ticket, preview.Name))
	replaced, scope := launchInkRecoveryProject(t, ctx, destination, owner, project.ID)
	replacementInk, err := replaced.WorkspaceInk(ctx, scope)
	mustInkRecovery(t, err)
	if !reflect.DeepEqual(replacementInk, archived) {
		t.Fatal("replacement did not restore archive state", replacementInk, archived)
	}
	_, err = replaced.ReturnFromProject(ctx, project.ID, scope.EnvironmentRevision, false)
	mustInkRecovery(t, err)
	rollback, err := destination.RollbackInfo(ctx, owner)
	mustInkRecovery(t, err)
	if rollback == nil {
		t.Fatal("replacement lost its outgoing profile generation")
	}
	mustInkRecovery(t, destination.RestoreProfile(ctx, owner, rollback.Ticket, rollback.Name))
	rolledBack, scope := launchInkRecoveryProject(t, ctx, destination, owner, project.ID)
	rolledBackInk, err := rolledBack.WorkspaceInk(ctx, scope)
	mustInkRecovery(t, err)
	if !reflect.DeepEqual(rolledBackInk, retained) {
		t.Fatal("rollback changed outgoing annotation identities, order or history", rolledBackInk, retained)
	}
	withoutLast := recoveryInkChange(t, ctx, rolledBack, scope, rolledBackInk, core.InkChange{Action: "undo"})
	if !withoutLast.CanRedo || !reflect.DeepEqual(withoutLast.Entries, third.Entries) {
		t.Fatal("rollback lost the final reversible gesture", withoutLast)
	}
	restoredLast := recoveryInkChange(t, ctx, rolledBack, scope, withoutLast, core.InkChange{Action: "redo"})
	if !reflect.DeepEqual(restoredLast.Entries, retained.Entries) {
		t.Fatal("redo allocated new identities or changed the order", restoredLast)
	}
}

func TestDiscardInitiatedProjectRemovesWorkspaceInkHistory(t *testing.T) {
	ctx := context.Background()
	store, owner, err := Open(ctx, t.TempDir())
	mustInkRecovery(t, err)
	defer store.Close()
	menu := core.NewMenu(owner, store)
	project, err := menu.CreateProject(ctx, "Discarded drawing")
	mustInkRecovery(t, err)
	scope, _ := inkRecoveryScope(t, ctx, menu)
	layer, err := menu.WorkspaceInk(ctx, scope)
	mustInkRecovery(t, err)
	layer = recoveryInkDraw(t, ctx, menu, scope, layer, 15, "#112233")
	undone := recoveryInkChange(t, ctx, menu, scope, layer, core.InkChange{Action: "undo"})
	if !undone.CanRedo {
		t.Fatal("expected a retained mark before discarding the Project")
	}
	_, err = menu.ReturnFromProject(ctx, project.ID, scope.EnvironmentRevision, true)
	mustInkRecovery(t, err)
	var history, marks int
	err = store.db.QueryRowContext(ctx, `SELECT
		(SELECT count(*) FROM workspace_ink WHERE workspace_id=?),
		(SELECT count(*) FROM workspace_marks WHERE workspace_id=?)`,
		scope.WorkspaceID, scope.WorkspaceID).Scan(&history, &marks)
	mustInkRecovery(t, err)
	if history != 0 || marks != 0 {
		t.Fatalf("discard retained %d annotation layers and %d marks", history, marks)
	}
	var archive bytes.Buffer
	mustInkRecovery(t, menu.ExportProfile(ctx, &archive))
}

func mustInkRecovery(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func inkRecoveryScope(t *testing.T, ctx context.Context, menu *core.Menu) (core.FocusScope, core.ProjectSnapshot) {
	t.Helper()
	snap, err := menu.Projects(ctx)
	mustInkRecovery(t, err)
	if snap.ActiveProject == nil || snap.Workspaces == nil {
		t.Fatal("test requires an active Project and Workspace")
	}
	return core.FocusScope{
		ProjectID: snap.ActiveProject.ID, WorkspaceID: snap.Workspaces.Selected,
		EnvironmentRevision: snap.Environment.Revision, WorkspaceRevision: snap.Workspaces.Revision,
	}, snap
}

func launchInkRecoveryProject(t *testing.T, ctx context.Context, store *Store, owner, id string) (*core.Menu, core.FocusScope) {
	t.Helper()
	menu := core.NewMenu(owner, store)
	snap, err := menu.Projects(ctx)
	mustInkRecovery(t, err)
	for _, project := range snap.Projects {
		if project.ID == id {
			_, err = menu.LaunchProject(ctx, id, project.Revision, snap.Environment.Revision)
			mustInkRecovery(t, err)
			scope, _ := inkRecoveryScope(t, ctx, menu)
			return menu, scope
		}
	}
	t.Fatalf("restored Project %s is missing", id)
	return nil, core.FocusScope{}
}

func recoveryInkDraw(t *testing.T, ctx context.Context, menu *core.Menu, scope core.FocusScope, ink core.WorkspaceInk, x int64, stroke string) core.WorkspaceInk {
	t.Helper()
	return recoveryInkChange(t, ctx, menu, scope, ink, core.InkChange{
		Action: "draw", Rect: &core.Rect{X: x, Y: 20, Width: 30, Height: 25},
		Draw: &core.DrawContent{Kind: "line", Points: []core.Point{{}, {X: 1, Y: 1}}, Stroke: stroke, Width: 2, Opacity: 1},
	})
}

func recoveryInkChange(t *testing.T, ctx context.Context, menu *core.Menu, scope core.FocusScope, ink core.WorkspaceInk, change core.InkChange) core.WorkspaceInk {
	t.Helper()
	change.Revision = ink.Revision
	updated, err := menu.ChangeWorkspaceInk(ctx, scope, change)
	mustInkRecovery(t, err)
	if updated.WorkspaceID != scope.WorkspaceID || updated.Revision <= ink.Revision {
		t.Fatal("mutation changed the Workspace identity or reused a revision", updated)
	}
	return updated
}
