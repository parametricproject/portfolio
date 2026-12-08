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

func TestSessionToSQLiteAcrossRestart(t *testing.T) {
	ctx := context.Background()
	home := t.TempDir()
	const host = "127.0.0.1:54321"
	const origin = "http://" + host
	var previousToken, previousID string
	for launch := 0; launch < 2; launch++ {
		store, id, err := storage.Open(ctx, home)
		if err != nil {
			t.Fatal(err)
		}
		server, code := localhttp.New(host, core.NewMenu(id, store), frontend.Files())
		request := func(method, path, body, token string, status int) []byte {
			t.Helper()
			r := httptest.NewRequest(method, origin+path, strings.NewReader(body))
			r.Header.Set("Origin", origin)
			r.Header.Set("Content-Type", "application/json")
			if token != "" {
				r.Header.Set("Authorization", "Bearer "+token)
			}
			w := httptest.NewRecorder()
			server.ServeHTTP(w, r)
			if w.Code != status {
				t.Fatalf("%s %s: got %d, want %d", method, path, w.Code, status)
			}
			return w.Body.Bytes()
		}
		request("GET", "/api/profile", "", previousToken, 401)
		var session struct{ Token string }
		if err = json.Unmarshal(request("POST", "/api/session", `{"code":"`+code+`"}`, "", 200), &session); err != nil {
			t.Fatal(err)
		}
		if launch == 0 {
			request("PATCH", "/api/profile", `{"name":"Review / local","revision":1}`, session.Token, 200)
		} else if id != previousID {
			t.Fatal("profile identity changed")
		}
		var p core.Profile
		if err = json.Unmarshal(request("GET", "/api/profile", "", session.Token, 200), &p); err != nil || p.Name != "Review / local" || p.ID != id || p.Revision != 2 {
			t.Fatal(p, err)
		}
		server.Invalidate()
		if err = store.Close(); err != nil {
			t.Fatal(err)
		}
		previousToken, previousID = session.Token, id
	}
}
