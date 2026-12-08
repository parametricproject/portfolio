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

func TestAuthenticatedRecoveryLifecycle(t *testing.T) {
	store, id, err := storage.Open(context.Background(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	const host = "127.0.0.1:31415"
	const origin = "http://" + host
	server, code := localhttp.New(host, core.NewMenu(id, store), frontend.Files())
	token := ""
	call := func(path, typ string, data []byte, want int) []byte {
		t.Helper()
		req := httptest.NewRequest("POST", origin+path, bytes.NewReader(data))
		req.Header.Set("Origin", origin)
		req.Header.Set("Content-Type", typ)
		req.Header.Set("Authorization", "Bearer "+token)
		w := httptest.NewRecorder()
		server.ServeHTTP(w, req)
		if w.Code != want {
			t.Fatalf("%s: %d: %.100s", path, w.Code, w.Body.Bytes())
		}
		return w.Body.Bytes()
	}
	call("/api/recovery/export", "", nil, 401)
	login, _ := json.Marshal(map[string]string{"code": code})
	var session struct{ Token string }
	if err = json.Unmarshal(call("/api/session", "application/json", login, 200), &session); err != nil {
		t.Fatal(err)
	}
	token = session.Token
	backup := call("/api/recovery/export", "", nil, 200)
	call("/api/recovery/inspect", "application/json", backup, 415)
	var preview core.RecoveryPreview
	if err = json.Unmarshal(call("/api/recovery/inspect", "application/zip", backup, 200), &preview); err != nil {
		t.Fatal(err)
	}
	if !preview.Installed || preview.ProfileID != id {
		t.Fatal(preview)
	}
	confirm, _ := json.Marshal(map[string]string{"ticket": preview.Ticket, "confirmation": preview.Name})
	call("/api/recovery/rollback", "application/json", confirm, 409)
	call("/api/recovery/restore", "application/json", confirm, 204)
	call("/api/recovery/export", "", nil, 401)
	call("/api/recovery/restore", "application/json", confirm, 401)
}
