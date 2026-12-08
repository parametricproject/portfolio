package main

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"portfolio/internal/localhttp"
	"strings"
	"testing"

	"portfolio/frontend"
	"portfolio/internal/core"

	"portfolio/internal/storage"
)

func TestSuggestedEmptyFocusWorkflow(t *testing.T) {
	ctx := context.Background()
	home := t.TempDir()
	store, owner, err := storage.Open(ctx, home)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { store.Close() }()
	const host = "127.0.0.1:31415"
	const origin = "http://" + host
	menu := core.NewMenu(owner, store)
	server, code := localhttp.New(host, menu, frontend.Files())
	var token string
	call := func(method, path string, body any, status int, result any) {
		t.Helper()
		data, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		r := httptest.NewRequest(method, origin+path, strings.NewReader(string(data)))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Origin", origin)
		r.Header.Set("Authorization", "Bearer "+token)
		w := httptest.NewRecorder()
		server.ServeHTTP(w, r)
		if w.Code != status {
			t.Fatalf("%s: %d %s", path, w.Code, w.Body.String())
		}
		if result != nil {
			if err = json.Unmarshal(w.Body.Bytes(), result); err != nil {
				t.Fatal(err)
			}
		}
	}
	var session struct{ Token string }
	call("POST", "/api/projects/folders", map[string]any{"action": "create", "name": "Work"}, 401, nil)
	call("POST", "/api/session", map[string]any{"code": code}, 200, &session)
	token = session.Token
	var folder core.ProjectFolder
	call("POST", "/api/projects/folders", map[string]any{"action": "create", "name": "Work"}, 200, &folder)
	var project core.Project
	call("POST", "/api/projects", map[string]any{"name": "Composition", "folderId": folder.ID}, 200, &project)
	var snap core.ProjectSnapshot
	call("GET", "/api/projects", nil, 200, &snap)
	if len(snap.Projects) != 0 || snap.ActiveProject.FolderID != folder.ID {
		t.Fatal(snap)
	}
	scope := core.FocusScope{ProjectID: project.ID, WorkspaceID: snap.Workspaces.Selected, EnvironmentRevision: snap.Environment.Revision, WorkspaceRevision: snap.Workspaces.Revision}
	requests := []struct {
		key, body, side string
		x, y            int
	}{
		{"62ddae8f-42a8-4c4e-a4cf-a58e6d861370", "", "", 0, 0},
		{"68da86cc-e000-46ea-a938-b83c0dc0e973", "Below", "below", 0, 344},
		{"57af6bc6-3f6f-4819-8ee5-f9941dfc4abd", "Right", "right", 504, 0},
	}
	receipts := make([]core.FocusReceipt, len(requests))
	for i, v := range requests {
		payload := map[string]any{"projectId": scope.ProjectID, "workspaceId": scope.WorkspaceID, "workspaceRevision": scope.WorkspaceRevision, "environmentRevision": scope.EnvironmentRevision, "requestId": v.key, "compositionRevision": i + 1, "body": v.body, "x": v.x, "y": v.y}
		if i == 0 {
			payload["initialType"] = "empty"
			call("POST", "/api/v1/focus/create", payload, 400, nil)
			payload["initialType"] = "wb03.table"
			payload["rowCount"] = 0
			payload["columnCount"] = 3
			call("POST", "/api/v1/focus/create", payload, 400, nil)
			payload["rowCount"] = 2
		}
		if v.side != "" {
			// Reproduce the rejected UI request before sending the native command.
			payload["initialType"] = "empty"
			payload["body"] = ""
			payload["side"] = v.side
			call("POST", "/api/v1/focus/create", payload, 400, nil)
			delete(payload, "side")
		}
		call("POST", "/api/v1/focus/create", payload, 200, &receipts[i])
	}
	call("POST", "/api/projects/return", map[string]any{"id": project.ID, "environmentRevision": scope.EnvironmentRevision}, 200, nil)
	call("GET", "/api/projects", nil, 200, &snap)
	if len(snap.Projects) != 1 || snap.Projects[0].FolderID != folder.ID {
		t.Fatal(snap)
	}
	call("POST", "/api/projects/move", map[string]any{"id": project.ID, "revision": snap.Projects[0].Revision}, 400, nil)
	call("POST", "/api/projects/move", map[string]any{"id": project.ID, "folderId": "", "revision": snap.Projects[0].Revision}, 200, &project)
	call("POST", "/api/projects/folders", map[string]any{"action": "delete", "id": folder.ID, "revision": folder.Revision, "confirmation": "Work"}, 200, nil)
	if err = store.Close(); err != nil {
		t.Fatal(err)
	}
	store, owner, err = storage.Open(ctx, home)
	if err != nil {
		t.Fatal(err)
	}
	menu = core.NewMenu(owner, store)
	env, err := menu.LaunchProject(ctx, project.ID, project.Revision, 0)
	if err != nil {
		t.Fatal(err)
	}
	scope.EnvironmentRevision = env.Revision
	for i, receipt := range receipts {
		d, e := menu.FocusDetail(ctx, scope, receipt.FocusID)
		r := requests[i]
		if e != nil || d.Focus.Rect != (core.Rect{X: int64(r.x), Y: int64(r.y), Width: 480, Height: 320}) || (i == 0 && (len(d.Elements) != 1 || d.Elements[0].Structured == nil || len(d.Elements[0].Structured.Rows) != 2 || len(d.Elements[0].Structured.Columns) != 3 || d.Elements[0].ID != receipt.ElementID)) || (i > 0 && (len(d.Elements) != 0 || receipt.ElementID != "")) {
			t.Fatal(d, e)
		}
	}
}
