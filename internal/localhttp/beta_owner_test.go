// SPDX-License-Identifier: Apache-2.0
package localhttp

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"portfolio/internal/primary"
	"portfolio/internal/storage"
	"strings"
	"testing"
	"time"
)

func TestLANOnboarding(t *testing.T) {
	const origin = "http://portfolio.local:8188"
	ctx := context.Background()
	s, _, err := storage.Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	code, err := s.IssueSetup(ctx)
	if err != nil {
		t.Fatal(err)
	}
	host := primary.New(s)
	api, err := NewPrimaryAPI(host, origin)
	if err != nil {
		t.Fatal(err)
	}
	var cookie *http.Cookie
	var auth struct{ CSRF, SessionID, InstallationID, OwnerID string }
	req := func(method, path string, body any, status int) *httptest.ResponseRecorder {
		t.Helper()
		b, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		r := httptest.NewRequest(method, origin+"/api/owner/"+path, strings.NewReader(string(b)))
		r.Header.Set("Origin", origin)
		r.Header.Set("Content-Type", "application/json")
		if cookie != nil {
			r.AddCookie(cookie)
			r.Header.Set("X-Portfolio-CSRF", auth.CSRF)
		}
		w := httptest.NewRecorder()
		api.ServeHTTP(w, r)
		if w.Code != status {
			t.Fatalf("%s: %d %s", path, w.Code, w.Body.String())
		}
		return w
	}
	const password = "test only installation passphrase"
	req("POST", "setup", map[string]string{"password": password, "credential": code}, 204)
	req("POST", "setup", map[string]string{"password": password, "credential": code}, 401)
	req("POST", "login", map[string]any{"password": password, "remember": true}, 400)
	w := req("POST", "login", map[string]string{"password": password}, 200)
	cookie = w.Result().Cookies()[0]
	if cookie.Secure || !cookie.HttpOnly || cookie.Name == primaryCookie || !cookie.Expires.IsZero() {
		t.Fatal("incorrect HTTP cookie policy")
	}
	if err = json.Unmarshal(w.Body.Bytes(), &auth); err != nil || auth.OwnerID == "" || auth.InstallationID == "" {
		t.Fatal("missing identity")
	}
	list, err := host.Inventory(cookie.Value, auth.CSRF)
	if err != nil || len(list) != 1 || list[0].Expires.Sub(list[0].Created) != 8*time.Hour {
		t.Fatal(list, err)
	}
	req("POST", "certificate", nil, 403)
	req("PUT", "policy", map[string]any{"password": password, "httpHours": 3, "protectedHours": 20, "rememberedHours": 48}, 204)
	req("POST", "password", map[string]string{"password": password, "newPassword": "replacement test passphrase"}, 204)
	req("GET", "sessions", nil, 401)
	req("POST", "login", map[string]string{"password": password}, 401)
}
