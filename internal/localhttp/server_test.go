package localhttp

import (
	"context"
	"encoding/json"
	"errors"
	"net/http/httptest"
	"portfolio/internal/storage"
	"strings"
	"testing"
	"time"

	"portfolio/frontend"
	"portfolio/internal/core"
)

const host = "127.0.0.1:54321"
const origin = "http://" + host

type profiles struct {
	core.Installation
	core.Directories
	core.Reminders
	core.Projects
	profile core.Profile
	err     error
}

func (p *profiles) Read(context.Context, string) (core.Profile, error) { return p.profile, p.err }
func (p *profiles) Rename(_ context.Context, id, name string, rev int64) (core.Profile, error) {
	if p.profile.Revision != rev {
		return core.Profile{}, core.ErrConflict
	}
	p.profile.Name = name
	p.profile.Revision++
	return p.profile, p.err
}
func call(s *Server, method, path, body, token, site string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, origin+path, strings.NewReader(body))
	if site != "" {
		req.Header.Set("Origin", site)
	}
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	w := httptest.NewRecorder()
	s.ServeHTTP(w, req)
	return w
}
func TestSessionAndProfile(t *testing.T) {
	repo := &profiles{profile: core.Profile{ID: "active", Name: "Personal", Revision: 1}}
	s, code := New(host, core.NewMenu("active", repo), frontend.Files())
	body := "{\"code\":\"" + code + "\"}"
	for _, tt := range []struct {
		method, path, body, site string
		status                   int
	}{
		{"GET", "/api/profile", "", "", 401}, {"POST", "/api/session", body, "", 403}, {"POST", "/api/session", body, "http://other", 403}, {"POST", "/api/session", "{}{}", origin, 400}, {"POST", "/api/session", strings.Repeat("x", 4097), origin, 413}, {"POST", "/api/session", "{}", origin, 401},
	} {
		if w := call(s, tt.method, tt.path, tt.body, "", tt.site); w.Code != tt.status {
			t.Fatal(tt.path, w.Code)
		}
	}
	w := call(s, "POST", "/api/session", body, "", origin)
	var session struct{ Token string }
	if err := json.Unmarshal(w.Body.Bytes(), &session); err != nil || session.Token == "" || w.Code != 200 {
		t.Fatal("exchange failed")
	}
	if w = call(s, "POST", "/api/session", body, "", origin); w.Code != 401 {
		t.Fatal("replay")
	}
	for _, tt := range []struct {
		method, path, body, site string
		status                   int
	}{
		{"PATCH", "/api/profile", `{"name":"Test","revision":1}`, "", 403},
		{"PATCH", "/api/profile", `{"name":"Test","revision":1}`, origin, 200},
		{"PATCH", "/api/profile", `{"name":"Other","revision":1}`, origin, 409},
		{"PATCH", "/api/profile", `{"id":"other","name":"X","revision":2}`, origin, 400},
		{"PATCH", "/api/profile", `{"name":"","revision":2}`, origin, 400},
		{"GET", "/api/profile", "", "", 200}, {"GET", "/api/profiles/other", "", "", 404},
		{"POST", "/api/execute", "{}", origin, 404},
	} {
		if w = call(s, tt.method, tt.path, tt.body, session.Token, tt.site); w.Code != tt.status {
			t.Fatal(tt, w.Code)
		}
	}
	repo.err = errors.New("private file path")
	if w = call(s, "GET", "/api/profile", "", session.Token, ""); w.Code != 500 || strings.Contains(w.Body.String(), "private file path") {
		t.Fatal("storage error disclosure")
	}
	repo.err = nil
	for _, body := range []string{"", "{}", `{"confirm":false}`} {
		if w = call(s, "DELETE", "/api/session", body, session.Token, origin); w.Code != 400 {
			t.Fatal("unconfirmed logout", w.Code)
		}
		if w = call(s, "GET", "/api/profile", "", session.Token, ""); w.Code != 200 {
			t.Fatal("unconfirmed logout invalidated token", w.Code)
		}
	}
	if w = call(s, "DELETE", "/api/session", `{"confirm":true}`, session.Token, origin); w.Code != 204 {
		t.Fatal(w.Code)
	}
	if w = call(s, "GET", "/api/profile", "", session.Token, ""); w.Code != 401 {
		t.Fatal("logout")
	}
}
func TestExpiryAndShutdown(t *testing.T) {
	s, code := New(host, nil, nil)
	s.launchUntil = time.Now()
	if tkn := s.exchange(code); tkn != "" {
		t.Fatal("expired code")
	}
	s, code = New(host, nil, nil)
	token := s.exchange(code)
	s.sessionUntil = time.Now()
	if call(s, "GET", "/api/profile", "", token, "").Code != 401 {
		t.Fatal("expired session")
	}
	s, code = New(host, nil, nil)
	token = s.exchange(code)
	s.Invalidate()
	if call(s, "GET", "/api/profile", "", token, "").Code != 401 || s.exchange(code) != "" {
		t.Fatal("shutdown")
	}
}
func TestEmbeddedBoundary(t *testing.T) {
	s, _ := New(host, nil, frontend.Files())
	req := httptest.NewRequest("GET", "http://example.com/", nil)
	w := httptest.NewRecorder()
	s.ServeHTTP(w, req)
	if w.Code != 403 {
		t.Fatal(w.Code)
	}
	w = call(s, "GET", "/", "", "", "")
	if w.Code != 200 || !strings.Contains(w.Body.String(), "/assets/") || !strings.Contains(w.Header().Get("Content-Security-Policy"), "frame-ancestors 'none'") || w.Header().Get("Access-Control-Allow-Origin") != "" {
		t.Fatal("embedded shell boundary")
	}
	for _, path := range []string{"/assets/../index.html", "/assets/%2e%2e/index.html", "/registry.sqlite3", "/assets/"} {
		if call(s, "GET", path, "", "", "").Code != 404 {
			t.Fatal(path)
		}
	}
}

func TestProfileWithoutHistoricalAssent(t *testing.T) {
	ctx := context.Background()
	store, id, err := storage.Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	s, code := New(host, core.NewMenu(id, store), frontend.Files())
	token := s.exchange(code)
	w := call(s, "PATCH", "/api/profile", `{"name":"Saved","revision":1}`, token, origin)
	if w.Code != 200 {
		t.Fatal(w.Code, w.Body.String())
	}
	w = call(s, "POST", "/api/recovery/export", "", token, origin)
	if w.Code != 200 {
		t.Fatal(w.Code)
	}
}
