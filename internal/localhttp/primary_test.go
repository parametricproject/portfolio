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
)

func TestPrimaryHTTPSOwnerLifecycle(t *testing.T) {
	const site = "https://portfolio.home"
	const password = "test credential for local fixture"
	ctx := context.Background()
	s, profile, err := storage.Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err = s.SetOwnerPassword(ctx, password, false); err != nil {
		t.Fatal(err)
	}
	p, err := NewPrimaryAPI(primary.New(s), site)
	if err != nil {
		t.Fatal(err)
	}
	var cookie *http.Cookie
	var csrf string
	var headers map[string]string
	req := func(method, path, body string, want int) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, site+path, strings.NewReader(body))
		r.Header.Set("Origin", site)
		r.Header.Set("Content-Type", "application/json")
		if cookie != nil {
			r.AddCookie(cookie)
		}
		if csrf != "" {
			r.Header.Set("X-Portfolio-CSRF", csrf)
		}
		for k, v := range headers {
			r.Header.Set(k, v)
		}
		w := httptest.NewRecorder()
		p.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatal(path, w.Code, w.Body.String())
		}
		return w
	}
	login := func() {
		w := req("POST", "/api/owner/login", `{"password":"`+password+`"}`, 200)
		cookies := w.Result().Cookies()
		if len(cookies) != 1 {
			t.Fatal(len(cookies))
		}
		cookie = cookies[0]
		if !cookie.Secure || !cookie.HttpOnly || cookie.SameSite != http.SameSiteStrictMode || cookie.Path != "/" || cookie.Domain != "" {
			t.Fatal("invalid cookie attributes")
		}
		var out struct{ CSRF string }
		if json.Unmarshal(w.Body.Bytes(), &out) != nil || out.CSRF == "" || strings.Contains(w.Body.String(), cookie.Value) {
			t.Fatal("invalid login response")
		}
		csrf = out.CSRF
	}
	req("GET", "/api/owner/sessions", "", 401)
	headers = map[string]string{"X-Forwarded-Host": "portfolio.home"}
	req("POST", "/api/owner/login", "{}", 403)
	headers = nil
	login()
	firstCookie, firstCSRF := cookie, csrf
	csrf = ""
	req("POST", "/api/owner/browser-session", "", 401)
	headers = map[string]string{"X-Portfolio-Tab": "open"}
	resumed := req("POST", "/api/owner/browser-session", "", 200)
	var bootstrap struct{ CSRF string }
	if err = json.Unmarshal(resumed.Body.Bytes(), &bootstrap); err != nil || bootstrap.CSRF != firstCSRF || len(resumed.Result().Cookies()) != 0 {
		t.Fatal("fresh tab changed the session")
	}
	headers = nil
	csrf = firstCSRF
	login()
	secondCookie, secondCSRF := cookie, csrf
	req("POST", "/api/client-context", `{"profileId":"`+profile+`"}`, 200)
	w := req("GET", "/api/owner/sessions", "", 200)
	var inventory []primary.SessionInfo
	if json.Unmarshal(w.Body.Bytes(), &inventory) != nil || len(inventory) != 2 {
		t.Fatal("missing session inventory")
	}
	cookie, csrf = firstCookie, firstCSRF
	var target string
	for _, session := range inventory {
		if session.Current {
			target = session.ID
		}
	}
	req("POST", "/api/owner/revoke", `{"sessionId":"`+target+`","password":"`+password+`"}`, 204)
	cookie, csrf = secondCookie, secondCSRF
	req("GET", "/api/owner/sessions", "", 401)
	cookie, csrf = firstCookie, firstCSRF
	req("DELETE", "/api/owner/session", "", 204)
	req("GET", "/api/owner/sessions", "", 401)
}
