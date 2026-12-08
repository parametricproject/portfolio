// SPDX-License-Identifier: Apache-2.0
package storage

import (
	"context"
	"errors"
	"portfolio/internal/core"
	"testing"
)

func TestContextsKeepIndependentInitiationsAndWorkspaces(t *testing.T) {
	ctx := context.Background()
	s, id, err := Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	gen, err := s.Generation(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	a := &core.ClientNavigation{Scope: core.ClientContext{ContextID: "a", ProfileID: id, Generation: gen}}
	b := &core.ClientNavigation{Scope: core.ClientContext{ContextID: "b", ProfileID: id, Generation: gen}}
	run := func(nav *core.ClientNavigation, f func(*core.Menu) error) {
		t.Helper()
		if e := s.WithProfile(ctx, nav, f); e != nil {
			t.Fatal(e)
		}
	}
	var project core.Project
	var pending core.Project
	var scope core.FocusScope
	var receipt core.FocusReceipt
	run(a, func(m *core.Menu) error {
		project, err = m.CreateProject(ctx, "First")
		if err != nil {
			return err
		}
		snap, e := m.Projects(ctx)
		if e != nil {
			return e
		}
		scope = core.FocusScope{ProjectID: project.ID, WorkspaceID: snap.Workspaces.Selected, WorkspaceRevision: snap.Workspaces.Revision, EnvironmentRevision: snap.Environment.Revision}
		return nil
	})
	run(b, func(m *core.Menu) error {
		snap, e := m.Projects(ctx)
		if e != nil {
			return e
		}
		if snap.ActiveProject != nil || len(snap.Projects) != 0 {
			t.Fatal("foreign initiation visible")
		}
		if _, e = m.LaunchProject(ctx, project.ID, 1, 0); !errors.Is(e, core.ErrProjectMissing) {
			t.Fatal(e)
		}
		pending, e = m.CreateProject(ctx, "Second")
		return e
	})
	run(a, func(m *core.Menu) error {
		receipt, err = m.CreateFocus(ctx, scope, core.FocusCreation{RequestID: "41863367-0df3-42b2-b684-4cef792331ba", Revision: 1, InitialType: core.TextType})
		return err
	})
	run(b, func(m *core.Menu) error {
		if _, e := m.ReturnFromProject(ctx, pending.ID, b.Environment.Revision, true); e != nil {
			return e
		}
		snap, e := m.Projects(ctx)
		if e != nil {
			return e
		}
		if len(snap.Projects) != 1 {
			t.Fatal(snap.Projects)
		}
		env, e := m.LaunchProject(ctx, project.ID, snap.Projects[0].Revision, snap.Environment.Revision)
		if e != nil {
			return e
		}
		set, e := m.ChangeWorkspace(ctx, core.WorkspaceChange{Action: "create", Name: "Other", ProjectID: project.ID, EnvironmentRevision: &env.Revision, Revision: scope.WorkspaceRevision})
		if e != nil {
			return e
		}
		scope.WorkspaceRevision = set.Revision
		if set.Selected == scope.WorkspaceID {
			t.Fatal("new workspace not selected")
		}
		camera := set.Viewport
		camera.X = 8192
		camera.Height = 600
		camera.Zoom = 1
		saved, e := m.SaveViewport(ctx, core.ViewportChange{ProjectID: project.ID, WorkspaceID: set.Selected, WorkspaceRevision: set.Revision, EnvironmentRevision: env.Revision, Viewport: camera})
		if e != nil {
			return e
		}
		_, e = m.ChangeWorkspace(ctx, core.WorkspaceChange{Action: "select", ID: scope.WorkspaceID, ProjectID: project.ID, EnvironmentRevision: &env.Revision, Revision: set.Revision})
		if e != nil {
			return e
		}
		restored, e := m.ChangeWorkspace(ctx, core.WorkspaceChange{Action: "select", ID: set.Selected, ProjectID: project.ID, EnvironmentRevision: &env.Revision, Revision: set.Revision})
		if e == nil && restored.Viewport != saved {
			t.Fatal("client camera lost on return", restored.Viewport, saved)
		}
		if e != nil {
			return e
		}
		late := scope
		late.EnvironmentRevision = env.Revision
		_, e = m.EditText(ctx, late, core.TextChange{FocusID: receipt.FocusID, ElementID: receipt.ElementID, ContentRevision: 1, Body: "old tab input"})
		if !errors.Is(e, core.ErrConflict) {
			t.Fatal("departed tab edit accepted", e)
		}
		return nil
	})
	run(a, func(m *core.Menu) error {
		snap, e := m.Projects(ctx)
		if e != nil {
			return e
		}
		if snap.Workspaces.Selected != scope.WorkspaceID || snap.Workspaces.Revision != scope.WorkspaceRevision {
			t.Fatal("peer navigation affected selection or revision", snap.Workspaces)
		}
		_, e = m.EditText(ctx, scope, core.TextChange{FocusID: receipt.FocusID, ElementID: receipt.ElementID, ContentRevision: 1, Body: "independent edit"})
		return e
	})
}
