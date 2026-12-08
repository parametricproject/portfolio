package main

import (
	"portfolio/internal/core"
	"testing"
)

func TestSliceDAuthenticatedProjectionAndGuardedSource(t *testing.T) {
	call, unlock := newNativeHarness(t)
	for _, p := range []string{"/api/work-target", "/api/milestones", "/api/alerts", "/api/notification-policy", "/api/v1/focus/work"} {
		call("POST", p, nil, 401, nil)
	}
	unlock()
	var p core.Project
	call("POST", "/api/projects", map[string]string{"name": "Sources"}, 200, &p)
	var snap core.ProjectSnapshot
	call("GET", "/api/projects", nil, 200, &snap)
	scope := func(extras map[string]any) map[string]any {
		extras["projectId"] = p.ID
		extras["workspaceId"] = snap.Workspaces.Selected
		extras["environmentRevision"] = snap.Environment.Revision
		extras["workspaceRevision"] = snap.Workspaces.Revision
		return extras
	}
	var g core.FocusReceipt
	call("POST", "/api/v1/focus/create", scope(map[string]any{"body": "", "x": 0, "y": 0, "compositionRevision": 1, "requestId": "62ddae8f-42a8-4c4e-a4cf-a58e6d861370"}), 200, &g)
	var d core.FocusDetail
	call("POST", "/api/v1/focus/elements", scope(map[string]any{"focusId": g.FocusID, "action": "create", "revision": 1, "x": 0, "y": 0, "type": core.MilestoneType}), 200, &d)
	elem := d.Elements[1]
	cmd := scope(map[string]any{"focusId": g.FocusID, "elementId": elem.ID, "contentRevision": 1, "work": map[string]string{"title": "partial"}})
	call("POST", "/api/v1/focus/work", cmd, 400, nil)
	elem.Work.Title = "First checkpoint"
	cmd["work"] = elem.Work
	call("POST", "/api/v1/focus/work", cmd, 200, &d)
	call("POST", "/api/v1/focus/work", cmd, 409, nil)
	var rows []core.Milestone
	call("GET", "/api/milestones", nil, 200, &rows)
	if len(rows) != 1 || rows[0].Title != elem.Work.Title {
		t.Fatal(rows)
	}
	call("POST", "/api/directories/skills", map[string]any{"action": "create", "kind": "milestone", "body": elem.ID, "revision": 0}, 200, nil)
	pol := scope(map[string]any{"focusId": g.FocusID, "level": "focus", "revision": 1})
	call("PUT", "/api/notification-policy", pol, 400, nil)
	pol["enabled"] = nil
	call("PUT", "/api/notification-policy", pol, 200, nil)
	nav := core.WorkNavigation{Target: rows[0].WorkTarget, Origin: snap.Environment, WorkspaceRevision: snap.Workspaces.Revision}
	call("POST", "/api/work-target", nav, 409, nil)
	nav.Confirmed = true
	call("POST", "/api/work-target", nav, 200, nil)
	call("GET", "/api/alerts", nil, 200, nil)
}
