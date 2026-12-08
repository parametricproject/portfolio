// SPDX-License-Identifier: Apache-2.0
package localhttp

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"net/url"
	"portfolio/frontend"
	"portfolio/internal/core"
	"portfolio/internal/storage"
	"strings"
	"testing"
)

func TestNativeDownloadTicket(t *testing.T) {
	ctx := context.Background()
	store, id, err := storage.Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	server, code := New(host, core.NewMenu(id, store), frontend.Files())
	token := server.exchange(code)
	ticket := func() string {
		t.Helper()
		r := call(server, "POST", "/api/recovery/download-ticket", "", token, origin)
		var out struct{ Ticket string }
		if r.Code != 200 || json.Unmarshal(r.Body.Bytes(), &out) != nil || out.Ticket == "" {
			t.Fatal(r.Code)
		}
		return out.Ticket
	}
	download := func(ticket string) *httptest.ResponseRecorder {
		req := httptest.NewRequest("POST", origin+"/api/recovery/download", strings.NewReader(url.Values{"ticket": {ticket}}.Encode()))
		req.Header.Set("Origin", origin)
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		w := httptest.NewRecorder()
		server.ServeHTTP(w, req)
		return w
	}
	one := ticket()
	w := download(one)
	if w.Code != 200 || w.Header().Get("Content-Disposition") == "" || !strings.HasPrefix(w.Body.String(), "PK") {
		t.Fatal(w.Code)
	}
	if w = download(one); w.Code != 401 {
		t.Fatal(w.Code)
	}
	two := ticket()
	server.Invalidate()
	if w = download(two); w.Code != 401 {
		t.Fatal(w.Code)
	}
}
