package storage

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"portfolio/internal/core"
)

const dropRegistryForLegacyFixture = `DROP TABLE IF EXISTS alert_ack; DROP INDEX one_initiation; ALTER TABLE projects DROP COLUMN initiation_context;
 CREATE UNIQUE INDEX one_initiation ON projects(profile_id) WHERE initiated=1 AND deleted=0;
 DROP TRIGGER remove_entry_links; DROP TRIGGER remove_reminder_links; DROP TABLE context_links; DROP TABLE countdown_pending; DROP TABLE countdown_delivery; DROP TABLE countdown; DROP TABLE entity_relationships; DROP TABLE entity_aliases;
DROP INDEX live_source_key; ALTER TABLE native_sources DROP COLUMN source_key;
DROP INDEX live_source_name; CREATE UNIQUE INDEX live_source_name ON native_sources(kind,ifnull(parent_id,''),name COLLATE NOCASE) WHERE deleted=0;`
const dropWorkspaceInkForLegacyFixture = dropRegistryForLegacyFixture + "DROP TRIGGER computed_content_change;DROP TRIGGER computed_element_remove;DROP TRIGGER computed_source_change;DROP TRIGGER computed_source_add;DROP TABLE projection_clock;DROP TABLE sheet_dependencies;DROP TABLE sheet_cells; DROP TABLE sheet_axis_history; DELETE FROM element_types WHERE type IN('wb05.spreadsheet','wb02.chart'); DROP TRIGGER delete_workspace_ink; DROP TABLE workspace_marks; DROP TABLE workspace_ink;"

func TestInkGestureHistoryAndUnpublishedProject(t *testing.T) {
	ctx := context.Background()
	s, owner, err := Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	m := core.NewMenu(owner, s)
	p, err := m.CreateProject(ctx, "Whiteboard")
	if err != nil {
		t.Fatal(err)
	}
	snap, err := m.Projects(ctx)
	if err != nil {
		t.Fatal(err)
	}
	scope := core.FocusScope{ProjectID: p.ID, WorkspaceID: snap.Workspaces.Selected, WorkspaceRevision: snap.Workspaces.Revision, EnvironmentRevision: snap.Environment.Revision}
	state, err := m.WorkspaceInk(ctx, scope)
	if err != nil || state.Revision != 1 {
		t.Fatal(state, err)
	}
	stroke := core.InkChange{Action: "draw", Rect: &core.Rect{X: 230, Y: 15, Width: 220, Height: 90}, Draw: &core.DrawContent{Kind: "line", Points: []core.Point{{}, {X: 1, Y: 1}}, Stroke: "#abcdef", Opacity: 1, Width: 4}}
	apply := func(in core.InkChange) {
		t.Helper()
		in.Revision = state.Revision
		state, err = m.ChangeWorkspaceInk(ctx, scope, in)
		if err != nil {
			t.Fatal(err)
		}
	}
	apply(stroke)
	apply(stroke)
	two := state
	if len(two.Entries) != 2 || two.Entries[0].ID == two.Entries[1].ID {
		t.Fatal(two)
	}
	erase := core.InkChange{Action: "erase", IDs: []string{two.Entries[0].ID, two.Entries[1].ID}}
	apply(erase)
	if len(state.Entries) != 0 {
		t.Fatal(state)
	}
	apply(core.InkChange{Action: "undo"})
	if !reflect.DeepEqual(state.Entries, two.Entries) || !state.CanRedo {
		t.Fatal(state)
	}
	bad := core.InkChange{Action: "erase", Revision: state.Revision, IDs: []string{two.Entries[0].ID, newID()}}
	if _, err = m.ChangeWorkspaceInk(ctx, scope, bad); !errors.Is(err, core.ErrFocusMissing) {
		t.Fatal(err)
	}
	// The failure rolls back both the first erase and the attempted redo truncation.
	apply(core.InkChange{Action: "redo"})
	if len(state.Entries) != 0 {
		t.Fatal(state)
	}
	stale := stroke
	stale.Revision = two.Revision
	if _, err = m.ChangeWorkspaceInk(ctx, scope, stale); !errors.Is(err, core.ErrConflict) {
		t.Fatal(err)
	}
	apply(core.InkChange{Action: "undo"})
	apply(stroke)
	if state.CanRedo || len(state.Entries) != 3 {
		t.Fatal(state)
	}
	for range 70 {
		apply(stroke)
	}
	for range 64 {
		apply(core.InkChange{Action: "undo"})
	}
	if state.CanUndo || !state.CanRedo || len(state.Entries) != 9 {
		t.Fatal(state)
	}
	if _, err = m.ChangeWorkspaceInk(ctx, scope, core.InkChange{Action: "undo", Revision: state.Revision}); !errors.Is(err, core.ErrConflict) {
		t.Fatal(err)
	}
	composition, err := m.Composition(ctx, scope)
	if err != nil || composition.Revision != 1 || len(composition.Entries) != 0 {
		t.Fatal(composition, err)
	}
	snap, err = m.Projects(ctx)
	if err != nil || len(snap.Projects) != 0 || !snap.ActiveProject.Initiated {
		t.Fatal(snap, err)
	}
	if _, err = m.ReturnFromProject(ctx, p.ID, snap.Environment.Revision, false); !errors.Is(err, core.ErrConflict) {
		t.Fatal(err)
	}
	if _, err = m.ReturnFromProject(ctx, p.ID, snap.Environment.Revision, true); err != nil {
		t.Fatal(err)
	}
	var n int
	if err = s.db.QueryRow("SELECT (SELECT count(*) FROM workspace_marks)+(SELECT count(*) FROM workspace_ink)").Scan(&n); err != nil || n != 0 {
		t.Fatal(n, err)
	}
}

func TestInkUpgradePreservesStructuredGenesis(t *testing.T) {
	ctx := context.Background()
	s, owner, err := Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	m := core.NewMenu(owner, s)
	p, err := m.CreateProject(ctx, "Existing diagram")
	if err != nil {
		t.Fatal(err)
	}
	snap, err := m.Projects(ctx)
	if err != nil {
		t.Fatal(err)
	}
	scope := core.FocusScope{ProjectID: p.ID, WorkspaceID: snap.Workspaces.Selected, WorkspaceRevision: snap.Workspaces.Revision, EnvironmentRevision: snap.Environment.Revision}
	g := core.FocusCreation{RequestID: testRequestID, Revision: 1, InitialType: core.DrawType, InitialRect: &core.Rect{Width: 100, Height: 200}, Visual: core.Visual{Draw: &core.DrawContent{Kind: "ellipse", Stroke: "#123456", Width: 3, Opacity: .7}}}
	receipt, err := m.CreateFocus(ctx, scope, g)
	if err != nil {
		t.Fatal(err)
	}
	before, err := m.FocusDetail(ctx, scope, receipt.FocusID)
	if err != nil {
		t.Fatal(err)
	}
	_, err = s.db.Exec(dropWorkspaceInkForLegacyFixture + "PRAGMA user_version=18; CREATE TABLE workspace_marks(collision INTEGER);")
	if err != nil {
		t.Fatal(err)
	}
	if initialize(ctx, s.db, owner, "Personal", false) == nil {
		t.Fatal("migration should roll back")
	}
	var version, created int
	if err = s.db.QueryRow("SELECT user_version,(SELECT count(*) FROM sqlite_master WHERE name='workspace_ink') FROM pragma_user_version").Scan(&version, &created); err != nil || version != 18 || created != 0 {
		t.Fatal(version, created, err)
	}
	if _, err = s.db.Exec("DROP TABLE workspace_marks"); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err = initialize(ctx, s.db, owner, "Personal", false); err != nil {
			t.Fatal(err)
		}
	}
	after, err := m.FocusDetail(ctx, scope, receipt.FocusID)
	if err != nil || !reflect.DeepEqual(after, before) {
		t.Fatal(after, err)
	}
	replay, err := m.CreateFocus(ctx, scope, g)
	if err != nil || replay != receipt {
		t.Fatal(replay, err)
	}
	layer, err := m.WorkspaceInk(ctx, scope)
	if err != nil || len(layer.Entries) != 0 || layer.Revision != 1 {
		t.Fatal(layer, err)
	}
}

func TestInkScopeAcrossWorkspaceSwitch(t *testing.T) {
	ctx := context.Background()
	s, owner, err := Open(ctx, t.TempDir())
	mustInkRecovery(t, err)
	defer s.Close()
	m := core.NewMenu(owner, s)
	_, err = m.CreateProject(ctx, "Two whiteboards")
	mustInkRecovery(t, err)
	a, _ := inkRecoveryScope(t, ctx, m)
	_, err = m.CreateFocus(ctx, a, core.FocusCreation{Revision: 1, RequestID: testRequestID})
	mustInkRecovery(t, err)
	empty, err := m.WorkspaceInk(ctx, a)
	mustInkRecovery(t, err)
	marks := recoveryInkDraw(t, ctx, m, a, empty, 12, "#112233")
	set, err := m.ChangeWorkspace(ctx, core.WorkspaceChange{ProjectID: a.ProjectID, EnvironmentRevision: &a.EnvironmentRevision, Revision: a.WorkspaceRevision, Action: "create", Name: "Second"})
	mustInkRecovery(t, err)
	b := a
	b.WorkspaceID = set.Selected
	b.WorkspaceRevision = set.Revision
	layer, err := m.WorkspaceInk(ctx, b)
	mustInkRecovery(t, err)
	if len(layer.Entries) != 0 || layer.CanUndo {
		t.Fatal("another Workspace inherited annotations")
	}
	if _, err = m.ChangeWorkspaceInk(ctx, a, core.InkChange{Revision: marks.Revision, Action: "undo"}); !errors.Is(err, core.ErrEnvironment) {
		t.Fatal(err)
	}
	if _, err = m.ChangeWorkspaceInk(ctx, b, core.InkChange{Revision: 1, Action: "erase", IDs: []string{marks.Entries[0].ID}}); !errors.Is(err, core.ErrFocusMissing) {
		t.Fatal(err)
	}
	set, err = m.ChangeWorkspace(ctx, core.WorkspaceChange{ProjectID: a.ProjectID, EnvironmentRevision: &a.EnvironmentRevision, Revision: b.WorkspaceRevision, Action: "select", ID: a.WorkspaceID})
	mustInkRecovery(t, err)
	if _, err = m.WorkspaceInk(ctx, a); !errors.Is(err, core.ErrConflict) {
		t.Fatal(err)
	}
	a.WorkspaceRevision = set.Revision
	restored, err := m.WorkspaceInk(ctx, a)
	mustInkRecovery(t, err)
	if !reflect.DeepEqual(restored, marks) {
		t.Fatal("return lost mark identity or history")
	}
}

func TestInkRestoreChecksErasedGeometry(t *testing.T) {
	ctx := context.Background()
	store, owner, err := Open(ctx, t.TempDir())
	mustInkRecovery(t, err)
	defer store.Close()
	menu := core.NewMenu(owner, store)
	_, err = menu.CreateProject(ctx, "History validation")
	mustInkRecovery(t, err)
	scope, _ := inkRecoveryScope(t, ctx, menu)
	blank, err := menu.WorkspaceInk(ctx, scope)
	mustInkRecovery(t, err)
	state := recoveryInkDraw(t, ctx, menu, scope, blank, 3, "#224466")
	id := state.Entries[0].ID
	state = recoveryInkChange(t, ctx, menu, scope, state, core.InkChange{Action: "erase", IDs: []string{id}})
	if len(state.Entries) != 0 {
		t.Fatal("expected hidden mark")
	}
	_, err = store.db.Exec("UPDATE workspace_marks SET payload=json_set(payload,'$.rect.y',1081) WHERE id=?", id)
	mustInkRecovery(t, err)
	conn, err := store.db.Conn(ctx)
	mustInkRecovery(t, err)
	defer conn.Close()
	if err = validateArchivedInk(ctx, conn); !errors.Is(err, core.ErrArchive) {
		t.Fatal("invalid erased content accepted", err)
	}
}

func TestInkConcurrentStrokesAtSameRevision(t *testing.T) {
	ctx := context.Background()
	s, owner, err := Open(ctx, t.TempDir())
	mustInkRecovery(t, err)
	defer s.Close()
	m := core.NewMenu(owner, s)
	_, err = m.CreateProject(ctx, "Concurrent marker")
	mustInkRecovery(t, err)
	scope, _ := inkRecoveryScope(t, ctx, m)
	in := core.InkChange{Action: "draw", Revision: 1, Rect: &core.Rect{Width: 5, Height: 5}, Draw: &core.DrawContent{Kind: "ellipse", Stroke: "#111111", Width: 3, Opacity: 1}}
	start := make(chan struct{})
	result := make(chan error, 2)
	for range 2 {
		go func() { <-start; _, err := m.ChangeWorkspaceInk(ctx, scope, in); result <- err }()
	}
	close(start)
	conflicts := 0
	for range 2 {
		if err := <-result; errors.Is(err, core.ErrConflict) {
			conflicts++
		} else if err != nil {
			t.Fatal(err)
		}
	}
	layer, err := m.WorkspaceInk(ctx, scope)
	mustInkRecovery(t, err)
	if conflicts != 1 || layer.Revision != 2 || len(layer.Entries) != 1 {
		t.Fatal(conflicts, layer)
	}
}
