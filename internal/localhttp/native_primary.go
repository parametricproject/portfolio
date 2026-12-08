// SPDX-License-Identifier: Apache-2.0
package localhttp

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"portfolio/internal/core"
	"portfolio/internal/primary"
	"strings"
)

// The legacy dispatcher also contains host administration. Enumerate the
// native namespaces permitted to run with a borrowed profile handle.
func primaryNative(path string) bool {
	switch path {
	case "/api/client-context", "/api/preferences", "/api/settings", "/api/work-target", "/api/milestones", "/api/alerts", "/api/notification-policy", "/api/timer", "/api/reminders", "/api/reminders/due", "/api/projects", "/api/workspaces", "/api/sources":
		return true
	}
	for _, prefix := range []string{"/api/projects/", "/api/v1/focus/", "/api/workspaces/", "/api/directories/", "/api/sources/"} {
		if strings.HasPrefix(path, prefix) {
			return true
		}
	}
	return false
}

type jsonResponse struct {
	header http.Header
	status int
	body   bytes.Buffer
}

func (w *jsonResponse) Header() http.Header            { return w.header }
func (w *jsonResponse) WriteHeader(n int)              { w.status = n }
func (w *jsonResponse) Write(data []byte) (int, error) { return w.body.Write(data) }

func nativeCommand(r *http.Request, body []byte) (keyed, shared bool) {
	if r.Method == "GET" {
		return false, false
	}
	switch r.URL.Path {
	case "/api/workspaces/viewport", "/api/projects/launch":
		return false, false
	case "/api/projects/return", "/api/work-target":
		var in struct{ Discard bool }
		_ = json.Unmarshal(body, &in)
		return in.Discard, false
	case "/api/v1/focus/composition", "/api/v1/focus/detail", "/api/v1/focus/receipt", "/api/v1/focus/chart-projection", "/api/v1/focus/sheet-page", "/api/sources/search", "/api/sources/resolve", "/api/sources/file":
		return false, false
	case "/api/workspaces/ink", "/api/notification-policy":
		return r.Method == "PUT", r.Method == "PUT"
	case "/api/workspaces", "/api/sources/relationships", "/api/sources/links", "/api/timer":
		var in struct{ Action string }
		_ = json.Unmarshal(body, &in)
		if in.Action == "select" || in.Action == "list" || in.Action == "inspect" {
			return false, false
		}
	}
	if r.URL.Path == "/api/projects" && r.Method == "POST" {
		return true, false
	}
	return true, true
}

func (p *PrimaryAPI) native(w http.ResponseWriter, r *http.Request, token, csrf string, scope core.ClientContext) {
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 2<<20))
	if err != nil {
		fail(w, 413, "too_large")
		return
	}
	keyed, shared := nativeCommand(r, body)
	key := ""
	if keyed {
		key = r.Header.Get("Idempotency-Key")
		if key == "" {
			fail(w, 400, "retry_key_required")
			return
		}
	}
	out, err := p.host.Execute(r.Context(), token, csrf, scope, key, r.Method+" "+r.URL.Path, body, shared, func(menu *core.Menu) primary.Reply {
		capture := &jsonResponse{header: make(http.Header), status: 200}
		r.Body = io.NopCloser(bytes.NewReader(body))
		dispatcher := Server{menu: menu, contextID: scope.ContextID}
		dispatcher.dispatchAPI(capture, r)
		return primary.Reply{Status: capture.status, Body: capture.body.Bytes()}
	})
	if err != nil {
		primaryError(w, err)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(out.Status)
	if len(out.Body) > 0 {
		_, _ = w.Write(out.Body)
	}
}
