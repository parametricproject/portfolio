// Package localhttp serves the embedded browser client and its private API.
package localhttp

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"mime"
	"net/http"
	"path"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"portfolio/internal/core"
)

type Server struct {
	downloadScope             core.ClientContext
	downloadTicket            string
	downloadUntil             time.Time
	downloadSession           context.Context
	cancelDownloads           context.CancelFunc
	exportSlot                chan struct{}
	recoveryTickets           map[string]string // Operation-specific capabilities scoped to the current authenticated session.
	host                      string
	menu                      *core.Menu
	assets                    fs.FS
	mu                        sync.Mutex
	requests                  sync.Mutex // Serialize authorization and active-profile transitions.
	stop                      chan struct{}
	stopOnce                  sync.Once
	code, session, contextID  string
	launchUntil, sessionUntil time.Time
}

func secret() string {
	var b [24]byte
	rand.Read(b[:])
	return base64.RawURLEncoding.EncodeToString(b[:])
}
func New(host string, menu *core.Menu, assets fs.FS) (*Server, string) {
	code := secret()
	return &Server{exportSlot: make(chan struct{}, 1), host: host, menu: menu, assets: assets, stop: make(chan struct{}), code: code, launchUntil: time.Now().Add(5 * time.Minute)}, code
}
func (s *Server) Invalidate() {
	s.requests.Lock()
	defer s.requests.Unlock()
	s.invalidateSession()
}
func (s *Server) invalidateSession() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.code = ""
	s.stopDownloadsLocked()
	s.session = ""
	if s.menu != nil {
		s.menu.EndSession()
	}
}
func equal(a, b string) bool { return a != "" && subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1 }
func (s *Server) exchange(code string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !time.Now().Before(s.launchUntil) || !equal(s.code, code) {
		return ""
	}
	s.code = ""
	s.recoveryTickets = nil
	s.session = secret()
	s.contextID = secret()
	s.sessionUntil = time.Now().Add(8 * time.Hour)
	s.rotateDownloadsLocked()
	return s.session
}
func (s *Server) authorized(r *http.Request) bool {
	token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.session != "" && !time.Now().Before(s.sessionUntil) {
		s.session = ""
		s.stopDownloadsLocked()
		if s.menu != nil {
			s.menu.EndSession()
		}
	}
	return ok && equal(s.session, token)
}
func reply(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}
func fail(w http.ResponseWriter, status int, code string) {
	reply(w, status, map[string]string{"error": code})
}
func decode(w http.ResponseWriter, r *http.Request, v any) bool {
	return decodeLimited(w, r, v, 4096)
}
func decodeLimited(w http.ResponseWriter, r *http.Request, v any, limit int64) bool {
	mt, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || mt != "application/json" {
		fail(w, 415, "json_required")
		return false
	}
	r.Body = http.MaxBytesReader(w, r.Body, limit)
	data, err := io.ReadAll(r.Body)
	if err != nil {
		var large *http.MaxBytesError
		if errors.As(err, &large) {
			fail(w, 413, "too_large")
		} else {
			fail(w, 400, "invalid_body")
		}
		return false
	}
	if !utf8.Valid(data) {
		fail(w, 400, "invalid_json")
		return false
	}
	d := json.NewDecoder(bytes.NewReader(data))
	d.DisallowUnknownFields()
	if d.Decode(v) != nil || d.Decode(new(any)) != io.EOF || !validEscapes(data) {
		fail(w, 400, "invalid_json")
		return false
	}
	return true
}
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	h := w.Header()
	h.Set("Content-Security-Policy", "default-src 'none'; script-src 'self'; style-src 'self'; img-src 'self'; connect-src 'self'; base-uri 'none'; frame-ancestors 'none'; form-action 'self'")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Referrer-Policy", "no-referrer")
	h.Set("Cache-Control", "no-store")
	h.Set("X-Frame-Options", "DENY")
	if r.Host != s.host {
		fail(w, 403, "host_denied")
		return
	}
	origin := r.Header.Values("Origin")
	if len(origin) > 1 || (len(origin) == 1 && origin[0] != "http://"+s.host) || (r.Method != "GET" && len(origin) != 1) {
		fail(w, 403, "origin_denied")
		return
	}
	if r.URL.Path == "/api/session" && r.Method == "POST" {
		var in struct {
			Code string `json:"code"`
		}
		if !decode(w, r, &in) {
			return
		}
		token := s.exchange(in.Code)
		if token == "" {
			fail(w, 401, "launch_denied")
			return
		}
		reply(w, 200, map[string]string{"token": token})
		return
	}
	if r.URL.Path == "/api/recovery/download" || r.URL.Path == "/api/recovery/export" {
		s.downloadArchive(w, r)
		return
	}
	if strings.HasPrefix(r.URL.Path, "/api/") {
		s.serveAPI(w, r)
		return
	}
	serveAsset(w, r, s.assets)
}

func serveAsset(w http.ResponseWriter, r *http.Request, assets fs.FS) {
	if r.Method != "GET" {
		fail(w, 405, "method_denied")
		return
	}
	name := strings.TrimPrefix(r.URL.Path, "/")
	if name == "" {
		name = "index.html"
	} else if !strings.HasPrefix(name, "assets/") || !fs.ValidPath(name) {
		fail(w, 404, "missing_asset")
		return
	}
	data, err := fs.ReadFile(assets, name)
	if err != nil {
		fail(w, 404, "missing_asset")
		return
	}
	typ := mime.TypeByExtension(path.Ext(name))
	w.Header().Set("Content-Type", typ)
	w.Write(data)
}

func (s *Server) serveAPI(w http.ResponseWriter, r *http.Request) {
	s.requests.Lock()
	defer s.requests.Unlock()
	if !s.authorized(r) {
		fail(w, 401, "session_required")
		return
	}
	s.dispatchAPI(w, r)
}

func (s *Server) dispatchAPI(w http.ResponseWriter, r *http.Request) {
	if strings.HasPrefix(r.URL.Path, "/api/media/") {
		s.serveMedia(w, r)
		return
	}
	if strings.HasPrefix(r.URL.Path, "/api/recovery/") {
		s.serveRecovery(w, r)
		return
	}
	var result any
	var err error
	switch {
	case r.URL.Path == "/api/client-context" && r.Method == "GET":
		result, err = s.menu.ClientContext(r.Context(), s.contextID)
	case r.URL.Path == "/api/session" && r.Method == "DELETE":
		if !confirmed(w, r) {
			return
		}
		s.invalidateSession()
		w.WriteHeader(204)
		return
	case r.URL.Path == "/api/work-target" && r.Method == "POST":
		var in core.WorkNavigation
		if !decode(w, r, &in) {
			return
		}
		result, err = s.menu.NavigateWork(r.Context(), in)
	case r.URL.Path == "/api/milestones" && r.Method == "GET":
		result, err = s.menu.Milestones(r.Context())
	case r.URL.Path == "/api/alerts" && r.Method == "POST":
		var in struct{ ID, Occurrence string }
		if !decode(w, r, &in) {
			return
		}
		err = s.menu.AcknowledgeAlert(r.Context(), in.ID, in.Occurrence)
	case r.URL.Path == "/api/alerts" && r.Method == "GET":
		result, err = s.menu.Alerts(r.Context())
	case r.URL.Path == "/api/notification-policy" && (r.Method == "POST" || r.Method == "PUT"):
		var wire struct {
			core.FocusScope
			FocusID  *string         `json:"focusId"`
			Revision *int64          `json:"revision"`
			Level    string          `json:"level"`
			Enabled  json.RawMessage `json:"enabled"`
		}
		if !decode(w, r, &wire) {
			return
		}
		if wire.FocusID == nil {
			fail(w, 400, "invalid_policy")
			return
		}
		in := core.PolicyRequest{FocusScope: wire.FocusScope, FocusID: *wire.FocusID, Level: wire.Level}
		if r.Method == "PUT" {
			if wire.Revision == nil || *wire.Revision < 1 || wire.Level == "" || len(wire.Enabled) == 0 || json.Unmarshal(wire.Enabled, &in.Enabled) != nil {
				fail(w, 400, "invalid_policy")
				return
			}
			in.Revision = *wire.Revision
		} else if wire.Level != "" || wire.Revision != nil || wire.Enabled != nil {
			fail(w, 400, "invalid_policy")
			return
		}
		result, err = s.menu.Policy(r.Context(), in)
	case r.URL.Path == "/api/sources" && r.Method == "GET":
		result, err = s.menu.Sources(r.Context())
	case r.URL.Path == "/api/sources" && r.Method == "POST":
		in, ok := sourceCommand(w, r)
		if !ok {
			return
		}
		result, err = s.menu.ChangeSource(r.Context(), in)
	case r.URL.Path == "/api/sources/copy" && r.Method == "POST":
		var q core.CopyRequest
		if !decode(w, r, &q) {
			return
		}
		result, err = s.menu.CopyFile(r.Context(), q)
	case r.URL.Path == "/api/sources/links" && r.Method == "POST":
		var q core.LinkRequest
		if !decode(w, r, &q) {
			return
		}
		result, err = s.menu.Links(r.Context(), q)
	case r.URL.Path == "/api/timer" && (r.Method == "POST" || r.Method == "GET"):
		var q core.TimerRequest
		if r.Method == "GET" {
			q.Action = "read"
		} else if !decode(w, r, &q) {
			return
		}
		result, err = s.menu.Countdown(r.Context(), q)
	case r.URL.Path == "/api/sources/search" && r.Method == "POST":
		var q core.SourceSearch
		if !decodeLimited(w, r, &q, 32<<10) {
			return
		}
		result, err = s.menu.SearchSources(r.Context(), q)
	case r.URL.Path == "/api/sources/relationships" && r.Method == "POST":
		var q core.EdgeRequest
		if !decode(w, r, &q) {
			return
		}
		result, err = s.menu.Relationships(r.Context(), q)
	case r.URL.Path == "/api/sources/resolve" && r.Method == "POST":
		var in struct {
			IDs []string `json:"ids"`
		}
		if !decodeLimited(w, r, &in, 32<<10) {
			return
		}
		result, err = s.menu.ResolveSources(r.Context(), in.IDs)
	case r.URL.Path == "/api/sources/file" && r.Method == "POST":
		var in struct {
			ID string `json:"id"`
		}
		if !decode(w, r, &in) {
			return
		}
		result, err = s.menu.ReadManagedFile(r.Context(), in.ID)
	case strings.HasPrefix(r.URL.Path, "/api/v1/focus/"):
		var handled bool
		result, err, handled = s.focusRequest(w, r)
		if !handled {
			return
		}
	case r.URL.Path == "/api/workspaces/ink" && r.Method == "POST":
		var scope core.FocusScope
		if !decode(w, r, &scope) {
			return
		}
		result, err = s.menu.WorkspaceInk(r.Context(), scope)
	case r.URL.Path == "/api/workspaces/ink" && r.Method == "PUT":
		var in struct {
			core.FocusScope
			core.InkChange
		}
		if !decodeLimited(w, r, &in, 128<<10) {
			return
		}
		result, err = s.menu.ChangeWorkspaceInk(r.Context(), in.FocusScope, in.InkChange)
		switch {
		case errors.Is(err, core.ErrFocus):
			fail(w, 400, "invalid_annotation")
			return
		case errors.Is(err, core.ErrFocusMissing):
			fail(w, 404, "annotation_missing")
			return
		case errors.Is(err, core.ErrCapacity):
			fail(w, 413, "annotation_capacity")
			return
		}
	case r.URL.Path == "/api/workspaces/viewport" && r.Method == "PUT":
		var in struct {
			ProjectID           string  `json:"projectId"`
			WorkspaceID         string  `json:"workspaceId"`
			X                   *int64  `json:"x"`
			Zoom                float64 `json:"zoom"`
			Y                   *int64  `json:"y"`
			Height              int     `json:"height"`
			Revision            int64   `json:"revision"`
			EnvironmentRevision *int64  `json:"environmentRevision"`
			WorkspaceRevision   int64   `json:"workspaceRevision"`
		}
		if !decode(w, r, &in) {
			return
		}
		if in.X == nil || in.Y == nil || in.EnvironmentRevision == nil {
			fail(w, 400, "invalid_workspace")
			return
		}
		result, err = s.menu.SaveViewport(r.Context(), core.ViewportChange{ProjectID: in.ProjectID, WorkspaceID: in.WorkspaceID, EnvironmentRevision: *in.EnvironmentRevision, WorkspaceRevision: in.WorkspaceRevision, Viewport: core.Viewport{X: *in.X, Y: *in.Y, Height: in.Height, Zoom: in.Zoom, Revision: in.Revision}})
	case r.URL.Path == "/api/workspaces" && r.Method == "POST":
		var in core.WorkspaceChange
		if !decode(w, r, &in) {
			return
		}
		result, err = s.menu.ChangeWorkspace(r.Context(), in)
	case r.URL.Path == "/api/projects" && r.Method == "GET":
		result, err = s.menu.Projects(r.Context())
	case r.URL.Path == "/api/projects/folders" && r.Method == "POST":
		var in core.FolderCommand
		if !decode(w, r, &in) {
			return
		}
		result, err = s.menu.WriteProjectFolder(r.Context(), in)
	case r.URL.Path == "/api/projects/move" && r.Method == "POST":
		var in struct {
			ID       string  `json:"id"`
			FolderID *string `json:"folderId"`
			Revision int64   `json:"revision"`
		}
		if !decode(w, r, &in) {
			return
		}
		if in.FolderID == nil {
			fail(w, 400, "invalid_project")
			return
		}
		result, err = s.menu.MoveProject(r.Context(), in.ID, *in.FolderID, in.Revision)
	case r.URL.Path == "/api/projects" && r.Method == "POST":
		var in struct {
			Name     string `json:"name"`
			FolderID string `json:"folderId"`
		}
		if !decode(w, r, &in) {
			return
		}
		result, err = s.menu.CreateProjectInFolder(r.Context(), in.Name, in.FolderID)
	case r.URL.Path == "/api/projects" && r.Method == "PATCH":
		var in struct {
			ID       string `json:"id"`
			Name     string `json:"name"`
			Revision int64  `json:"revision"`
		}
		if !decode(w, r, &in) {
			return
		}
		result, err = s.menu.RenameProject(r.Context(), in.ID, in.Name, in.Revision)
	case r.URL.Path == "/api/projects" && r.Method == "DELETE":
		var in struct {
			ID           string `json:"id"`
			Confirmation string `json:"confirmation"`
			Revision     int64  `json:"revision"`
		}
		if !decode(w, r, &in) {
			return
		}
		err = s.menu.DeleteProject(r.Context(), in.ID, in.Confirmation, in.Revision)
		if err == nil {
			w.WriteHeader(204)
			return
		}
	case r.URL.Path == "/api/projects/launch" && r.Method == "POST":
		var in struct {
			ID                  string `json:"id"`
			Revision            int64  `json:"revision"`
			EnvironmentRevision *int64 `json:"environmentRevision"`
		}
		if !decode(w, r, &in) {
			return
		}
		if in.EnvironmentRevision == nil {
			fail(w, 400, "invalid_project")
			return
		}
		result, err = s.menu.LaunchProject(r.Context(), in.ID, in.Revision, *in.EnvironmentRevision)
	case r.URL.Path == "/api/projects/return" && r.Method == "POST":
		var in struct {
			ReminderID          string `json:"reminderId"`
			Discard             bool   `json:"discard"`
			ID                  string `json:"id"`
			EnvironmentRevision *int64 `json:"environmentRevision"`
		}
		if !decode(w, r, &in) {
			return
		}
		if in.EnvironmentRevision == nil {
			fail(w, 400, "invalid_project")
			return
		}
		result, err = s.menu.ReturnToMenu(r.Context(), in.ID, *in.EnvironmentRevision, in.Discard, in.ReminderID)
	case r.URL.Path == "/api/reminders/due" && r.Method == "GET":
		result, err = s.menu.DueCount(r.Context())
	case r.URL.Path == "/api/reminders" && r.Method == "GET":
		result, err = s.menu.Reminders(r.Context())
	case r.URL.Path == "/api/reminders" && r.Method == "POST":
		var in core.ReminderChange
		if !decodeLimited(w, r, &in, 64<<10) {
			return
		}
		err = s.menu.ChangeReminder(r.Context(), in)
	case strings.HasPrefix(r.URL.Path, "/api/directories/"):
		tree := strings.TrimPrefix(r.URL.Path, "/api/directories/")
		switch r.Method {
		case "GET":
			result, err = s.menu.Directory(r.Context(), tree)
		case "POST":
			var in core.DirectoryChange
			if !decodeLimited(w, r, &in, 64<<10) {
				return
			}
			var id string
			id, err = s.menu.ChangeDirectory(r.Context(), tree, in)
			result = map[string]string{"id": id}
		default:
			fail(w, 405, "method_denied")
			return
		}
	case r.URL.Path == "/api/settings" && r.Method == "GET":
		result, err = s.menu.Settings(r.Context())
	case r.URL.Path == "/api/preferences" && r.Method == "PUT":
		var in struct {
			Bindings         map[string]string `json:"bindings"`
			NotificationTime string            `json:"notificationTime"`
			ShowOverlayHints *bool             `json:"showOverlayHints"`
			Revision         *int64            `json:"revision"`
		}
		if !decode(w, r, &in) {
			return
		}
		if in.ShowOverlayHints == nil || in.Revision == nil {
			fail(w, 400, "invalid_preferences")
			return
		}
		result, err = s.menu.SavePreferences(r.Context(), core.Preferences{NotificationTime: in.NotificationTime, Bindings: in.Bindings, ShowOverlayHints: *in.ShowOverlayHints, Revision: *in.Revision})
	case r.URL.Path == "/api/profiles" && r.Method == "POST":
		var in struct {
			Name string `json:"name"`
		}
		if !decode(w, r, &in) {
			return
		}
		result, err = s.menu.Create(r.Context(), in.Name)
	case r.URL.Path == "/api/profiles" && r.Method == "DELETE":
		var in struct {
			ID           string `json:"id"`
			Confirmation string `json:"confirmation"`
			Revision     int64  `json:"revision"`
		}
		if !decode(w, r, &in) {
			return
		}
		err = s.menu.Delete(r.Context(), in.ID, in.Confirmation, in.Revision)
		if err == nil {
			w.WriteHeader(204)
			return
		}
	case r.URL.Path == "/api/profile/switch" && r.Method == "POST":
		var in struct {
			ID string `json:"id"`
		}
		if !decode(w, r, &in) {
			return
		}
		_, err = s.menu.Switch(r.Context(), in.ID)
		if err == nil {
			s.mu.Lock()
			if s.session == "" {
				s.mu.Unlock()
				fail(w, 401, "session_required")
				return
			}
			s.recoveryTickets = nil
			s.session = secret()
			s.rotateDownloadsLocked()
			result = map[string]string{"token": s.session}
			s.mu.Unlock()
		}
	case r.URL.Path == "/api/shutdown" && r.Method == "POST":
		if !confirmed(w, r) {
			return
		}
		s.invalidateSession()
		w.WriteHeader(204)
		s.stopOnce.Do(func() { close(s.stop) })
		return
	case r.URL.Path == "/api/profile" && r.Method == "GET":
		result, err = s.menu.Profile(r.Context())
	case r.URL.Path == "/api/profile" && r.Method == "PATCH":
		var in struct {
			Name     string `json:"name"`
			Revision int64  `json:"revision"`
		}
		if !decode(w, r, &in) {
			return
		}
		result, err = s.menu.Rename(r.Context(), in.Name, in.Revision)
	default:
		fail(w, 404, "unknown_operation")
		return
	}
	switch {
	case err == nil:
		reply(w, 200, result)
	case errors.Is(err, core.ErrSourceMissing):
		fail(w, 404, "source_missing")
	case errors.Is(err, core.ErrSourceUsed):
		fail(w, 409, "source_in_use")
	case errors.Is(err, core.ErrSourceUnavailable):
		fail(w, 503, "source_unavailable")
	case errors.Is(err, core.ErrFocus):
		fail(w, 400, "invalid_focus")
	case errors.Is(err, core.ErrFocusMissing):
		fail(w, 404, "focus_not_found")
	case errors.Is(err, core.ErrRequestID):
		fail(w, 409, "request_id_conflict")
	case errors.Is(err, core.ErrWorkspace):
		fail(w, 400, "invalid_workspace")
	case errors.Is(err, core.ErrLastWorkspace):
		fail(w, 400, "last_workspace")
	case errors.Is(err, core.ErrProjectMissing):
		fail(w, 404, "project_not_found")
	case errors.Is(err, core.ErrProject):
		fail(w, 400, "invalid_project")
	case errors.Is(err, core.ErrEnvironment):
		fail(w, 409, "environment_conflict")
	case errors.Is(err, core.ErrReminder):
		fail(w, 400, "invalid_reminder")
	case errors.Is(err, core.ErrDirectory):
		fail(w, 400, "invalid_directory")
	case errors.Is(err, core.ErrBindings):
		fail(w, 400, "invalid_bindings")
	case errors.Is(err, core.ErrCalculationBudget):
		fail(w, 422, "calculation_budget")
	case errors.Is(err, core.ErrInvalid) && strings.HasPrefix(r.URL.Path, "/api/sources"):
		fail(w, 400, "invalid_source")
	case errors.Is(err, core.ErrInvalid):
		fail(w, 400, "invalid_profile")
	case errors.Is(err, core.ErrConflict):
		fail(w, 409, "stale_revision")
	case errors.Is(err, core.ErrOwnership):
		fail(w, 403, "profile_denied")
	default:
		fail(w, 500, "storage_unavailable")
	}
}

func confirmed(w http.ResponseWriter, r *http.Request) bool {
	var in struct {
		Confirm bool `json:"confirm"`
	}
	if !decode(w, r, &in) {
		return false
	}
	if !in.Confirm {
		fail(w, 400, "confirmation_required")
		return false
	}
	return true
}
