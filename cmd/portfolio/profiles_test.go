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

func TestProfileSettingsSessionLifecycle(t *testing.T) {
	home := t.TempDir()
	ctx := context.Background()
	store, first, err := storage.Open(ctx, home)
	if err != nil {
		t.Fatal(err)
	}
	const host = "127.0.0.1:31415"
	const origin = "http://" + host
	server, code := localhttp.New(host, core.NewMenu(first, store), frontend.Files())
	token := ""
	req := func(method, path string, body any, status int, out any) {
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
			t.Fatalf("%s %s: got %d %s", method, path, w.Code, w.Body)
		}
		if out != nil {
			if err = json.Unmarshal(w.Body.Bytes(), out); err != nil {
				t.Fatal(err)
			}
		}
	}
	var session struct{ Token string }
	login := func() {
		req("POST", "/api/session", map[string]string{"code": code}, 200, &session)
		token = session.Token
	}
	login()
	var second core.Profile
	req("POST", "/api/profiles", map[string]string{"name": "  "}, 400, nil)
	req("POST", "/api/profiles", map[string]string{"name": "Second"}, 200, &second)
	var settings core.Settings
	req("GET", "/api/settings", nil, 200, &settings)
	if len(settings.Profiles) != 2 || settings.DatabaseBytes <= 0 {
		t.Fatal(settings)
	}
	pref := settings.Preferences
	pref.Bindings["ArrowLeft"] = "h"
	pref.Bindings["ArrowRight"] = "h"
	req("PUT", "/api/preferences", pref, 400, nil)
	pref.Bindings["ArrowRight"] = "l"
	pref.ShowOverlayHints = false
	req("PUT", "/api/preferences", pref, 200, nil)
	req("PUT", "/api/preferences", pref, 409, nil)
	switchTo := func(id string) {
		req("POST", "/api/profile/switch", map[string]string{"id": id}, 200, &session)
		req("GET", "/api/settings", nil, 401, nil)
		req("PATCH", "/api/profile", map[string]any{"name": "Wrong", "revision": 1}, 401, nil)
		token = session.Token
	}
	req("POST", "/api/profile/switch", map[string]string{"id": "missing"}, 400, nil)
	switchTo(second.ID)
	req("GET", "/api/settings", nil, 200, &settings)
	if !settings.Preferences.ShowOverlayHints || settings.Preferences.Bindings["ArrowLeft"] != "ArrowLeft" {
		t.Fatal("preferences leaked")
	}
	req("PATCH", "/api/profile", map[string]any{"name": "Renamed", "revision": 1}, 200, &second)
	del := func(name string, revision int64, status int) {
		req("DELETE", "/api/profiles", map[string]any{"id": second.ID, "confirmation": name, "revision": revision}, status, nil)
	}
	del(second.Name, second.Revision, 400)
	store.Close()
	server.Invalidate()
	store, id, err := storage.Open(ctx, home)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	if id != second.ID {
		t.Fatal("lost active selection")
	}
	server, code = localhttp.New(host, core.NewMenu(id, store), frontend.Files())
	login()
	switchTo(first)
	req("GET", "/api/settings", nil, 200, &settings)
	if settings.Preferences.Bindings["ArrowRight"] != "l" || settings.Preferences.ShowOverlayHints {
		t.Fatal("preferences lost")
	}
	pref = settings.Preferences
	pref.Bindings = settings.Defaults
	req("PUT", "/api/preferences", pref, 200, nil)
	req("GET", "/api/settings", nil, 200, &settings)
	if settings.Preferences.Bindings["ArrowLeft"] != "ArrowLeft" || settings.Preferences.ShowOverlayHints {
		t.Fatal("reset changed unrelated setting")
	}
	del("Wrong", second.Revision, 409)
	del(second.Name, 1, 409)
	del(second.Name, second.Revision, 204)
	req("GET", "/api/settings", nil, 200, &settings)
	if len(settings.Profiles) != 1 || settings.Profiles[0].ID != first {
		t.Fatal(settings.Profiles)
	}
	req("POST", "/api/profile/switch", map[string]string{"id": second.ID}, 400, nil)
	req("POST", "/api/shutdown", map[string]bool{"confirm": false}, 400, nil)
	req("POST", "/api/shutdown", map[string]bool{"confirm": true}, 204, nil)
	req("GET", "/api/profile", nil, 401, nil)
}
