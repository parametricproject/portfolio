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

func TestAuthenticatedDirectories(t *testing.T) {
	ctx := context.Background()
	store, owner, err := storage.Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	const host = "127.0.0.1:31415"
	const origin = "http://" + host
	server, code := localhttp.New(host, core.NewMenu(owner, store), frontend.Files())
	token := ""
	call := func(method, path, body, site string, status int) string {
		t.Helper()
		r := httptest.NewRequest(method, origin+path, strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		if site != "" {
			r.Header.Set("Origin", site)
		}
		if token != "" {
			r.Header.Set("Authorization", "Bearer "+token)
		}
		w := httptest.NewRecorder()
		server.ServeHTTP(w, r)
		if w.Code != status {
			t.Fatalf("%s %s => %d %s", method, path, w.Code, w.Body)
		}
		return w.Body.String()
	}
	const path = "/api/directories/skills"
	call("GET", path, "", "", 401)
	call("GET", "/api/reminders", "", "", 401)
	call("GET", "/api/reminders/due", "", "", 401)
	body := call("POST", "/api/session", `{"code":"`+code+`"}`, origin, 200)
	var session struct{ Token string }
	if err = json.Unmarshal([]byte(body), &session); err != nil {
		t.Fatal(err)
	}
	token = session.Token
	create := `{"action":"create","revision":0,"kind":"text","label":"Note","body":"<literal>"}`
	call("POST", path, create, "http://example.org", 403)
	call("POST", path, strings.Repeat("x", 65537), origin, 413)
	call("POST", path, `{"action":"create","revision":0,"kind":"url","label":"Invalid","body":"javascript:alert(1)"}`, origin, 400)
	call("POST", path, `{"action":"create","revision":0,"profileId":"other","kind":"text","label":"Note"}`, origin, 400)
	call("POST", path, create, origin, 200)
	call("POST", path, create, origin, 409)
	var tree core.DirectoryTree
	if err = json.Unmarshal([]byte(call("GET", path, "", "", 200)), &tree); err != nil || len(tree.Entries) != 1 || tree.Entries[0].Body != "<literal>" {
		t.Fatal(tree, err)
	}
	call("POST", path, `{"action":"delete","revision":1,"id":"`+tree.Entries[0].ID+`"}`, origin, 400)
	call("GET", "/api/directories/notes", "", "", 200)
	call("GET", "/api/directories/unknown", "", "", 400)
	call("POST", "/api/directories/notes", create, origin, 400)
	call("POST", "/api/reminders", `{"action":"create","title":"Review"}`, "http://example.org", 403)
	call("POST", "/api/reminders", `{"action":"create","title":"Review","profileId":"another"}`, origin, 400)
	call("POST", "/api/reminders", `{"action":"create","title":"Review","recurrence":"daily"}`, origin, 400)
	call("POST", "/api/reminders", `{"action":"create","title":"Review"}`, origin, 200)
	var reminders []core.Reminder
	if err = json.Unmarshal([]byte(call("GET", "/api/reminders", "", "", 200)), &reminders); err != nil || len(reminders) != 1 || reminders[0].Title != "Review" {
		t.Fatal(reminders, err)
	}
	call("GET", "/api/reminders/due", "", "", 200)
}
