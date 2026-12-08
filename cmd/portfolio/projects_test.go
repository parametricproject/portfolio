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

func TestProjectAPI(t *testing.T) {
	store, id, err := storage.Open(context.Background(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	const host = "127.0.0.1:31415"
	const origin = "http://" + host
	menu := core.NewMenu(id, store)
	s, code := localhttp.New(host, menu, frontend.Files())
	token := ""
	request := func(method, path, site, body string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, origin+path, strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		if site != "" {
			r.Header.Set("Origin", site)
		}
		r.Header.Set("Authorization", "Bearer "+token)
		w := httptest.NewRecorder()
		s.ServeHTTP(w, r)
		return w
	}
	call := func(method, path, site, body string, status int) []byte {
		t.Helper()
		w := request(method, path, site, body)
		if w.Code != status {
			t.Fatalf("%s %s: %d, %s", method, path, w.Code, w.Body.String())
		}
		return w.Body.Bytes()
	}
	const path = "/api/projects"
	const viewportPath = "/api/workspaces/viewport"
	call("PUT", viewportPath, origin, "{}", 401)
	for _, p := range []string{path, path + "/launch", path + "/return", "/api/workspaces"} {
		call("POST", p, origin, "{}", 401)
	}
	call("GET", path, "", "", 401)
	var session struct{ Token string }
	if err = json.Unmarshal(call("POST", "/api/session", origin, `{"code":"`+code+`"}`, 200), &session); err != nil {
		t.Fatal(err)
	}
	token = session.Token
	call("POST", path, "https://other.invalid", `{"name":"Bad"}`, 403)
	call("POST", path, origin, `{"name":"Bad","profileId":"other"}`, 400)
	call("POST", path, origin, `{"name":"  "}`, 400)
	var p core.Project
	if err = json.Unmarshal(call("POST", path, origin, `{"name":"Plan"}`, 200), &p); err != nil || p.ID == "" {
		t.Fatal(p, err)
	}
	body := `{"id":"` + p.ID + `",`
	call("POST", path+"/return", origin, body+`"environmentRevision":1}`, 409)
	call("POST", "/api/workspaces", origin, `{"projectId":"`+p.ID+`","environmentRevision":1,"revision":1,"action":"create","name":"Early"}`, 400)
	var snap core.ProjectSnapshot
	if err = json.Unmarshal(call("GET", path, "", "", 200), &snap); err != nil || snap.Environment.ProjectID != p.ID || snap.Environment.Revision != 1 || len(snap.Projects) != 0 || snap.ActiveProject == nil || !snap.ActiveProject.Initiated || snap.ActiveProject.Name != "Plan" {
		t.Fatal(snap, err)
	}
	if snap.Workspaces == nil || len(snap.Workspaces.Entries) != 1 {
		t.Fatal(snap)
	}
	// Exercise the production service through the protected loopback handler.
	focusPath := "/api/v1/focus/"
	scope := `{"projectId":"` + p.ID + `","workspaceId":"` + snap.Workspaces.Selected + `","environmentRevision":1,"workspaceRevision":1`
	key := `,"requestId":"41863367-0df3-42b2-b684-4cef792331ba"`
	genesis := scope + key + `,"compositionRevision":1,"name":"Genesis","x":0,"y":760`
	call("POST", focusPath+"composition", "https://other.invalid", scope+"}", 403)
	call("POST", focusPath+"genesis", origin, genesis+"}", 400)
	call("POST", focusPath+"genesis", origin, genesis+`,"body":"\ud800"}`, 400)
	call("POST", focusPath+"genesis", origin, genesis+`,"body":"","foreign":true}`, 400)
	call("POST", focusPath+"genesis", origin, genesis+`,"body":"`+strings.Repeat("x", 16385)+`"}`, 400)
	var receipt core.FocusReceipt
	if err = json.Unmarshal(call("POST", focusPath+"genesis", origin, genesis+`,"body":""}`, 200), &receipt); err != nil || receipt.ElementID == "" || !receipt.FirstInProject {
		t.Fatal(receipt, err)
	}
	var recovered core.FocusReceipt
	if err = json.Unmarshal(call("POST", focusPath+"receipt", origin, scope+key+"}", 200), &recovered); err != nil || recovered != receipt {
		t.Fatal(recovered, err)
	}
	var detail core.FocusDetail
	if err = json.Unmarshal(call("POST", focusPath+"detail", origin, scope+`,"focusId":"`+receipt.FocusID+`"}`, 200), &detail); err != nil || detail.Focus.Rect.X != 0 || detail.Focus.Rect.Y != 0 || len(detail.Elements) != 1 || detail.Elements[0].ID != receipt.ElementID {
		t.Fatal(detail, err)
	}
	call("POST", focusPath+"genesis", origin, genesis+`,"body":"changed"}`, 409)
	call("POST", focusPath+"composition", origin, scope+"}", 200)
	call("POST", focusPath+"change", origin, scope+`,"focusId":"`+receipt.FocusID+`","action":"rename","revision":1,"name":"Plan"}`, 200)
	call("POST", focusPath+"change", origin, scope+`,"focusId":"`+receipt.FocusID+`","action":"delete","revision":2,"compositionRevision":2,"confirmation":"Plan","elementCount":1}`, 200)
	call("POST", focusPath+"detail", origin, scope+`,"focusId":"`+receipt.FocusID+`"}`, 404)
	// An omitted name is valid at Genesis. Nested geometry still requires
	// every coordinate, including an explicit zero for the origin.
	unnamed := scope + `,"requestId":"41863367-0df3-42b2-b684-4cef792332aa","compositionRevision":3,"x":0,"y":0,"body":""}`
	if err = json.Unmarshal(call("POST", focusPath+"create", origin, unnamed, 200), &receipt); err != nil {
		t.Fatal(err)
	}
	target := scope + `,"focusId":"` + receipt.FocusID + `"`
	rect := target + `,"action":"rectangle","revision":1,"rect":`
	call("POST", focusPath+"change", origin, rect+`{"x":0,"width":480,"height":320}}`, 400)
	call("POST", focusPath+"change", origin, rect+`{"x":0,"y":null,"width":480,"height":320}}`, 400)
	call("POST", focusPath+"change", origin, rect+`{"x":1.5,"y":0,"width":480,"height":320}}`, 400)
	call("POST", focusPath+"change", origin, rect+`{"x":1,"y":0,"width":480,"height":320}}`, 200)
	call("POST", focusPath+"change", origin, rect+`{"x":1,"y":0,"width":480,"height":320}}`, 409)
	call("POST", focusPath+"change", origin, target+`,"action":"layer","compositionRevision":4,"step":1}`, 400)
	if err = json.Unmarshal(call("POST", focusPath+"elements", origin, target+`,"action":"create","revision":2,"type":"wb08.text","x":0,"y":0}`, 200), &detail); err != nil || len(detail.Elements) != 1 {
		t.Fatal(detail, err)
	}
	elementID := detail.Elements[0].ID
	edit := target + `,"elementId":"` + elementID + `","contentRevision":1,"body":"saved"}`
	call("POST", focusPath+"text", "https://other.invalid", edit, 403)
	call("POST", focusPath+"text", origin, edit, 200)
	call("POST", focusPath+"text", origin, edit, 409)
	call("POST", focusPath+"change", origin, target+`,"action":"delete","revision":4,"compositionRevision":4,"confirmation":"`+receipt.FocusID+`","elementCount":1}`, 200)
	// An edit cannot target the tombstoned Focus or an Element outside its owner.
	text := target + `,"elementId":"` + elementID + `","contentRevision":1`
	call("POST", focusPath+"text", origin, text+"}", 400)
	call("POST", focusPath+"text", origin, text+`,"body":"updated"}`, 404)
	viewport := `{"projectId":"` + p.ID + `","workspaceId":"` + snap.Workspaces.Selected + `","environmentRevision":1,"workspaceRevision":1,"revision":1,"zoom":1.25,"y":14,"height":540`
	call("PUT", viewportPath, origin, viewport+"}", 400)
	call("PUT", viewportPath, "https://other.invalid", viewport+`,"x":12}`, 403)
	call("PUT", viewportPath, origin, viewport+`,"x":12}`, 200)
	call("PUT", viewportPath, origin, viewport+`,"x":12}`, 409)
	workspace := `{"projectId":"` + p.ID + `","environmentRevision":1,"revision":1,"action":"create","name":"Research"}`
	call("POST", "/api/workspaces", "https://other.invalid", workspace, 403)
	call("POST", "/api/workspaces", origin, workspace, 200)
	call("POST", "/api/workspaces", origin, workspace, 409)
	call("DELETE", path, origin, body+`"confirmation":"Plan","revision":2}`, 409)
	call("POST", path+"/return", origin, body+`"environmentRevision":0}`, 409)
	call("POST", path+"/return", origin, body+`"environmentRevision":1}`, 200)
	// Simultaneous launches from two tabs compete on the same environment revision.
	launch := body + `"revision":2,"environmentRevision":2}`
	result := make(chan int, 2)
	for i := 0; i < 2; i++ {
		go func() { result <- request("POST", path+"/launch", origin, launch).Code }()
	}
	a, b := <-result, <-result
	if !(a == 200 && b == 409 || a == 409 && b == 200) {
		t.Fatal(a, b)
	}
	call("POST", path+"/return", origin, body+`"environmentRevision":3}`, 200)
	call("DELETE", path, origin, body+`"confirmation":"wrong","revision":2}`, 400)
	call("DELETE", path, origin, body+`"confirmation":"Plan","revision":1}`, 409)
	call("DELETE", path, origin, body+`"confirmation":"Plan","revision":2}`, 204)
	if err = json.Unmarshal(call("POST", path, origin, `{"name":"Session"}`, 200), &p); err != nil {
		t.Fatal(err)
	}
	call("POST", path+"/return", origin, `{"id":"`+p.ID+`","environmentRevision":5,"discard":true}`, 200)
	call("DELETE", "/api/session", origin, `{"confirm":true}`, 204)
	call("GET", path, "", "", 401)
	call("POST", focusPath+"receipt", origin, scope+key+"}", 401)
	if after, err := menu.Projects(context.Background()); err != nil || after.Environment.ProjectID != "" || len(after.Projects) != 0 {
		t.Fatal(after, err)
	}
}
