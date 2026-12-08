package main

import (
	"testing"

	"portfolio/internal/core"
)

// Exercise the same authenticated creation and subsequent content operations
// used by the editor, including validation failures between successful edits.
func TestNativeAuthoringRefinement(t *testing.T) {
	call, unlock := newNativeHarness(t)
	unlock()
	var project core.Project
	call("POST", "/api/projects", map[string]string{"name": "Authoring"}, 200, &project)
	var snap core.ProjectSnapshot
	call("GET", "/api/projects", nil, 200, &snap)
	scope := func(fields map[string]any) map[string]any {
		fields["projectId"] = project.ID
		fields["workspaceId"] = snap.Workspaces.Selected
		fields["environmentRevision"] = snap.Environment.Revision
		fields["workspaceRevision"] = snap.Workspaces.Revision
		return fields
	}
	var genesis core.FocusReceipt
	call("POST", "/api/v1/focus/create", scope(map[string]any{"body": "original", "requestId": "62ddae8f-42a8-4c4e-a4cf-a58e6d861370", "x": 0, "y": 0, "compositionRevision": 1}), 200, &genesis)
	create := scope(map[string]any{"action": "create", "type": core.TextType, "focusId": genesis.FocusID, "revision": 1})
	const elements = "/api/v1/focus/elements"
	for _, invalid := range []any{nil, core.Rect{}, map[string]int{"x": 0, "y": 0, "width": 130}, core.Rect{Width: 17, Height: -3}, core.Rect{X: core.ElementLimit + 1, Width: 15, Height: 20}} {
		create["rect"] = invalid
		call("POST", elements, create, 400, nil)
	}
	rect := core.Rect{X: -23, Y: 400, Width: 237, Height: 79}
	create["rect"] = rect
	create["x"] = 0
	create["y"] = 0
	call("POST", elements, create, 400, nil)
	delete(create, "x")
	delete(create, "y")
	create["type"] = core.ListType
	call("POST", elements, create, 400, nil)
	create["type"] = core.TextType
	var detail core.FocusDetail
	call("POST", elements, create, 200, &detail)
	box := detail.Elements[1]
	if box.Rect != rect || box.FocusID != genesis.FocusID || box.ID == genesis.ElementID || box.Body != "" {
		t.Fatal(box)
	}
	call("POST", elements, create, 409, nil)
	text := scope(map[string]any{"focusId": box.FocusID, "elementId": box.ID, "contentRevision": 1, "body": "Applied text"})
	call("POST", "/api/v1/focus/text", text, 200, &detail)
	text["body"] = "stale"
	call("POST", "/api/v1/focus/text", text, 409, nil)
	delete(create, "rect")
	create["type"] = core.ListType
	create["x"] = 34
	create["y"] = 89
	create["revision"] = detail.Focus.Revision
	call("POST", elements, create, 200, &detail)
	list := detail.Elements[2]
	w := *list.Work
	save := scope(map[string]any{"focusId": list.FocusID, "elementId": list.ID, "contentRevision": 1})
	write := func(status int) {
		t.Helper()
		save["work"] = w
		call("POST", "/api/v1/focus/work", save, status, &detail)
		if status == 200 {
			save["contentRevision"] = detail.Elements[2].ContentRevision
			w = *detail.Elements[2].Work
		}
	}
	w.Items = []core.ListItem{{Title: " ", References: []string{}}}
	write(400)
	w.Items = []core.ListItem{}
	w.Title = "Packing"
	write(200)
	plain := core.ListItem{Title: "Bring notes", References: []string{}}
	w.Items = []core.ListItem{{References: []string{}}, plain, {References: []string{}}}
	write(200)
	if len(w.Items) != 1 {
		t.Fatal("blank draft rows persisted", w.Items)
	}
	first := w.Items[0].ID
	if first == "" || w.Items[0].Date != "" || w.Items[0].Time != "" || w.Items[0].Recurrence != "" {
		t.Fatal(w)
	}
	w.Items = append(w.Items, core.ListItem{Title: "Prepare", Date: "2028-04-01", Time: "10:15", Recurrence: "weekly", References: []string{}})
	write(200)
	second := w.Items[1].ID
	w.Items[0].Completed = true
	write(200)
	w.Items[0].Completed = false
	write(200)
	w.Items[0].Title = ""
	write(400)
	w.Items[0].Title = "Bring notes"
	w.Items[1].Title = ""
	write(400)
	var refreshed core.FocusDetail
	call("POST", "/api/v1/focus/detail", scope(map[string]any{"focusId": genesis.FocusID}), 200, &refreshed)
	saved := refreshed.Elements[2].Work.Items
	if len(saved) != 2 || saved[0].ID != first || saved[0].Completed || saved[1].ID != second || saved[1].Time != "10:15" || refreshed.Elements[1].Rect != rect || refreshed.Elements[1].Body != "Applied text" || refreshed.Elements[0].Body != "original" {
		t.Fatal(refreshed)
	}
}

func TestUnavailableProfileAlertPreservesInitiation(t *testing.T) {
	call, unlock := newNativeHarness(t)
	unlock()
	var project core.Project
	call("POST", "/api/projects", map[string]string{"name": "Unfinished Project"}, 200, &project)
	var snap core.ProjectSnapshot
	call("GET", "/api/projects", nil, 200, &snap)
	call("POST", "/api/projects/return", map[string]any{"id": project.ID, "environmentRevision": snap.Environment.Revision, "discard": true, "reminderId": "retired-alert"}, 409, nil)
	var after core.ProjectSnapshot
	call("GET", "/api/projects", nil, 200, &after)
	if after.Environment != snap.Environment || after.ActiveProject == nil || !after.ActiveProject.Initiated || after.ActiveProject.ID != project.ID {
		t.Fatal(after)
	}
}
