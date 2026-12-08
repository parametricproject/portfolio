package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http/httptest"
	"portfolio/internal/localhttp"
	"testing"

	"portfolio/frontend"
	"portfolio/internal/core"

	"portfolio/internal/storage"
)

type testRequest func(method, path string, body any, want int, result any)

func newNativeHarness(t *testing.T) (testRequest, func()) {
	t.Helper()
	store, owner, err := storage.Open(context.Background(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	const host = "127.0.0.1:31415"
	const origin = "http://" + host
	server, launch := localhttp.New(host, core.NewMenu(owner, store), frontend.Files())
	token := ""
	call := func(method, path string, body any, want int, result any) {
		t.Helper()
		data, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequest(method, origin+path, bytes.NewReader(data))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Origin", origin)
		req.Header.Set("Authorization", "Bearer "+token)
		w := httptest.NewRecorder()
		server.ServeHTTP(w, req)
		if w.Code != want {
			t.Fatalf("%s %s: %d %s", method, path, w.Code, w.Body.String())
		}
		if result != nil {
			if err = json.Unmarshal(w.Body.Bytes(), result); err != nil {
				t.Fatal(err)
			}
		}
	}
	return call, func() {
		t.Helper()
		var login struct{ Token string }
		call("POST", "/api/session", map[string]string{"code": launch}, 200, &login)
		token = login.Token
	}
}

func TestSliceCAuthenticatedEditorAndSources(t *testing.T) {
	call, unlock := newNativeHarness(t)
	for _, path := range []string{"/api/v1/focus/elements", "/api/sources", "/api/sources/file", "/api/sources/resolve"} {
		call("POST", path, map[string]any{}, 401, nil)
	}
	unlock()
	call("POST", "/api/sources", map[string]any{"action": "domain", "name": "Domain", "parentId": "not-a-domain"}, 400, nil)
	var sources []core.NativeSource
	call("POST", "/api/sources", map[string]any{"action": "import", "name": "safe.txt", "data": "YWJj"}, 200, &sources)
	var file core.ManagedFile
	call("POST", "/api/sources/file", map[string]string{"id": sources[0].ID}, 200, &file)
	if string(file.Data) != "abc" {
		t.Fatal(file)
	}
	var p core.Project
	call("POST", "/api/projects", map[string]string{"name": "Element integration"}, 200, &p)
	var snap core.ProjectSnapshot
	call("GET", "/api/projects", nil, 200, &snap)
	scope := func(fields map[string]any) map[string]any {
		fields["projectId"] = p.ID
		fields["workspaceId"] = snap.Workspaces.Selected
		fields["environmentRevision"] = snap.Environment.Revision
		fields["workspaceRevision"] = snap.Workspaces.Revision
		return fields
	}
	var receipt core.FocusReceipt
	call("POST", "/api/v1/focus/create", scope(map[string]any{"compositionRevision": 1, "requestId": "62ddae8f-42a8-4c4e-a4cf-a58e6d861370", "body": "<literal>", "x": 0, "y": 0}), 200, &receipt)
	var detail core.FocusDetail
	cmd := scope(map[string]any{"action": "create", "focusId": receipt.FocusID, "revision": 1, "type": "wb08.text", "x": -50, "y": 88})
	call("POST", "/api/v1/focus/elements", cmd, 200, &detail)
	call("POST", "/api/v1/focus/elements", cmd, 409, nil)
	text := scope(map[string]any{"focusId": receipt.FocusID, "elementId": detail.Elements[1].ID, "contentRevision": 1, "body": "\ufffc", "spans": []map[string]any{{"start": 0, "end": 1, "reference": sources[0].ID, "color": "#006644"}}})
	call("POST", "/api/v1/focus/text", text, 200, &detail)
	if detail.Focus.Revision != 3 || detail.Elements[0].Body != "<literal>" || detail.Elements[1].Spans == nil {
		t.Fatal(detail)
	}
	text["contentRevision"] = 2
	text["spans"] = []map[string]any{{"start": 0, "end": 1, "unknownStyle": "x"}}
	call("POST", "/api/v1/focus/text", text, 400, nil)
	delete(cmd, "type")
	delete(cmd, "x")
	delete(cmd, "y")
	cmd["revision"] = 3
	cmd["action"] = "delete"
	cmd["ids"] = []string{receipt.ElementID}
	cmd["confirmedCount"] = 1
	call("POST", "/api/v1/focus/elements", cmd, 200, &detail)
	if detail.Focus.ID != receipt.FocusID || len(detail.Elements) != 1 {
		t.Fatal(detail)
	}
	call("POST", "/api/sources", map[string]any{"action": "delete", "id": sources[0].ID, "revision": 1, "confirm": true}, 409, nil)
}
