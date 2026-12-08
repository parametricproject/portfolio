// SPDX-License-Identifier: Apache-2.0
package localhttp

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"portfolio/frontend"
	"portfolio/internal/core"
	"portfolio/internal/primary"
)

const primaryCookie = "__Host-portfolio"

// PrimaryAPI exposes the session and scoped profile contracts to the in-process
// qualification harness. Listener startup is commissioned separately.
type PrimaryAPI struct {
	admission         chan struct{}
	loginSlots        chan struct{}
	mu                sync.Mutex
	tickets           map[[32]byte]formTicket
	host              *primary.Host
	origin, authority string
	protected         bool
	cookie            string
	Certificates      *primary.CertificateManager
}

func NewPrimaryAPI(host *primary.Host, origin string) (*PrimaryAPI, error) {
	u, err := url.Parse(origin)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Hostname() == "" || u.User != nil || origin != u.Scheme+"://"+u.Host {
		return nil, errors.New("invalid canonical browser origin")
	}
	cookie := primaryCookie
	if u.Scheme == "http" {
		cookie = "portfolio-lan"
	}
	return &PrimaryAPI{protected: u.Scheme == "https", cookie: cookie, loginSlots: make(chan struct{}, 2), admission: make(chan struct{}, 32), tickets: make(map[[32]byte]formTicket), host: host, origin: origin, authority: u.Host}, nil
}

func (p *PrimaryAPI) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; frame-ancestors 'none'; base-uri 'none'")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "no-referrer")
	if (r.TLS != nil) != p.protected || r.Host != p.authority || r.URL.RawQuery != "" && r.URL.Path != "/api/media/import" {
		fail(w, 403, "origin_denied")
		return
	}
	for k := range r.Header {
		lower := strings.ToLower(k)
		if lower == "forwarded" || strings.HasPrefix(lower, "x-forwarded-") {
			fail(w, 403, "forwarding_denied")
			return
		}
	}
	origin := r.Header.Values("Origin")
	if len(origin) > 1 || len(origin) == 1 && origin[0] != p.origin || r.Method != "GET" && len(origin) != 1 {
		fail(w, 403, "origin_denied")
		return
	}
	select {
	case p.admission <- struct{}{}:
		defer func() { <-p.admission }()
	default:
		fail(w, http.StatusServiceUnavailable, "host_busy")
		return
	}
	if r.Method == "GET" && (r.URL.Path == "/healthz" || r.URL.Path == "/readyz") {
		if r.URL.Path == "/readyz" && p.host.Ready(r.Context()) != nil {
			fail(w, 503, "maintenance")
			return
		}
		w.WriteHeader(204)
		return
	}
	if !strings.HasPrefix(r.URL.Path, "/api/") {
		w.Header().Set("Content-Security-Policy", "default-src 'none'; script-src 'self'; style-src 'self'; img-src 'self'; connect-src 'self'; base-uri 'none'; frame-ancestors 'none'; form-action 'self'")
		serveAsset(w, r, frontend.Files())
		return
	}
	route := r.Method + " " + r.URL.Path
	ctx := r.Context()
	if route == "GET /api/owner/status" {
		initialized, err := p.host.Initialized(ctx)
		if err != nil {
			primaryError(w, err)
			return
		}
		reply(w, 200, map[string]bool{"initialized": initialized, "protected": p.protected})
		return
	}
	if route == "POST /api/owner/setup" {
		var in struct{ Credential, Password string }
		if !decode(w, r, &in) {
			return
		}
		if err := p.host.Setup(ctx, in.Credential, in.Password); err != nil {
			primaryError(w, err)
			return
		}
		w.WriteHeader(204)
		return
	}
	if route == "POST /api/owner/login" {
		select {
		case p.loginSlots <- struct{}{}:
			defer func() { <-p.loginSlots }()
		default:
			fail(w, 429, "limit_reached")
			return
		}
		var input struct {
			Password    string `json:"password"`
			Remember    bool   `json:"remember"`
			DeviceLabel string `json:"deviceLabel"`
		}
		if !decode(w, r, &input) {
			return
		}
		description := browserDescription(r.UserAgent())
		label := strings.TrimSpace(input.DeviceLabel)
		if label == "" {
			label = description
		}
		auth, err := p.host.LoginDevice(ctx, input.Password, p.protected, input.Remember, core.DeviceInfo{DeviceLabel: label, DeviceDescription: description})
		if err != nil {
			primaryError(w, err)
			return
		}
		cookie := &http.Cookie{Name: p.cookie, Value: auth.Token, Path: "/", Secure: p.protected, HttpOnly: true, SameSite: http.SameSiteStrictMode}
		if input.Remember {
			cookie.Expires = auth.Expires
		}
		http.SetCookie(w, cookie)
		p.authReply(w, r, auth.CSRF, auth.SessionID)
		return
	}
	cookies := r.CookiesNamed(p.cookie)
	if route == "POST /api/owner/browser-session" {
		tab := r.Header.Values("X-Portfolio-Tab")
		if len(cookies) != 1 || len(tab) != 1 || tab[0] != "open" {
			fail(w, 401, "session_required")
			return
		}
		id, csrf, err := p.host.BrowserSession(cookies[0].Value)
		if err != nil {
			primaryError(w, err)
			return
		}
		p.authReply(w, r, csrf, id)
		return
	}
	headers := r.Header.Values("X-Portfolio-CSRF")
	if route == "POST /api/recovery/download" && len(cookies) == 1 {
		if _, _, err := p.host.BrowserSession(cookies[0].Value); err != nil {
			primaryError(w, err)
			return
		}
		ticket, ok := p.consumeForm(w, r, cookies[0].Value)
		if !ok {
			return
		}
		p.bulk(w, r, cookies[0].Value, ticket.csrf, ticket.scope)
		return
	}
	if len(cookies) != 1 || len(headers) != 1 {
		fail(w, 401, "session_required")
		return
	}
	token, csrf := cookies[0].Value, headers[0]
	if err := p.host.CheckSession(token, csrf); err != nil {
		primaryError(w, err)
		return
	}
	for _, header := range []string{"X-Portfolio-Context", "X-Portfolio-Profile", "X-Portfolio-Generation", "Idempotency-Key"} {
		if len(r.Header.Values(header)) > 1 {
			fail(w, 400, "ambiguous_scope")
			return
		}
	}
	scope := core.ClientContext{ContextID: r.Header.Get("X-Portfolio-Context"), ProfileID: r.Header.Get("X-Portfolio-Profile"), Generation: r.Header.Get("X-Portfolio-Generation")}
	if route == "POST /api/recovery/download-ticket" {
		p.nativeTicket(w, r, token, csrf, scope)
		return
	}
	if strings.HasPrefix(r.URL.Path, "/api/media/") || strings.HasPrefix(r.URL.Path, "/api/recovery/") {
		p.bulk(w, r, token, csrf, scope)
		return
	}
	var result any
	var err error
	switch route {
	case "POST /api/owner/retry-digest":
		if r.Header.Get("Content-Type") != "application/octet-stream" {
			fail(w, 415, "binary_required")
			return
		}
		digest := sha256.New()
		if _, e := io.Copy(digest, http.MaxBytesReader(w, r.Body, 16<<20)); e != nil {
			fail(w, 400, "invalid_digest_input")
			return
		}
		if err = p.host.CheckSession(token, csrf); err == nil {
			result = map[string]string{"sha256": hex.EncodeToString(digest.Sum(nil))}
		}
	case "GET /api/owner/policy":
		result, err = p.host.Policy(ctx)
	case "PUT /api/owner/policy":
		var in struct {
			Password string
			core.SessionPolicy
		}
		if !decode(w, r, &in) {
			return
		}
		err = p.host.ChangePolicy(ctx, token, csrf, in.Password, in.SessionPolicy)
	case "POST /api/owner/password":
		var in struct{ Password, NewPassword string }
		if !decode(w, r, &in) {
			return
		}
		err = p.host.ChangePassword(ctx, token, csrf, in.Password, in.NewPassword)
	case "GET /api/owner/diagnostics":
		result = map[string]any{"format": 1, "distribution": "primary-container", "https": p.protected, "sessionPersistence": "process-local", "registrySchema": 9, "profileSchema": 26}
	case "GET /api/owner/connectivity":
		info := map[string]any{"https": p.protected, "origin": p.origin, "replace": p.protected && p.Certificates != nil}
		if p.Certificates != nil {
			info["expires"], info["certificateFingerprint"] = p.Certificates.Status()
		}
		result = info
	case "POST /api/owner/certificate":
		if !p.protected || p.Certificates == nil {
			fail(w, 403, "protected_https_required")
			return
		}
		var in struct{ Password, Chain, Key string }
		if !decodeLimited(w, r, &in, 128<<10) {
			return
		}
		err = p.host.Fresh(ctx, token, csrf, in.Password, func() error { return p.Certificates.Replace(in.Chain, in.Key) })
		if errors.Is(err, primary.ErrCertificateStorage) {
			fail(w, 503, "certificate_not_published")
			return
		}
		if errors.Is(err, primary.ErrCertificateDurability) {
			fail(w, 503, "certificate_durability_uncertain")
			return
		}
		if errors.Is(err, primary.ErrCertificate) {
			fail(w, 400, err.Error())
			return
		}
	case "POST /api/owner/device":
		var in struct{ DeviceLabel string }
		if !decode(w, r, &in) {
			return
		}
		err = p.host.DescribeDevice(ctx, token, csrf, in.DeviceLabel)
	case "GET /api/owner/work":
		result, err = p.host.WorkList(ctx, token, csrf)
	case "PUT /api/client-context/work":
		var location core.WorkLocation
		if !decode(w, r, &location) {
			return
		}
		err = p.host.UpdateWork(ctx, token, csrf, scope, location)
	case "POST /api/client-context/park":
		err = p.host.Park(ctx, token, csrf, scope)
	case "GET /api/owner/inactive-contexts":
		result, err = p.host.InactiveContexts(ctx, token, csrf)
	case "DELETE /api/owner/inactive-contexts":
		var in struct{ ContextID, Password string }
		if !decode(w, r, &in) {
			return
		}
		err = p.host.ForgetInactive(ctx, token, csrf, in.ContextID, in.Password)
	case "DELETE /api/profiles":
		var in struct {
			ID, Generation, Confirmation, Password string
			Revision                               int64
		}
		if !decode(w, r, &in) {
			return
		}
		err = p.host.DeleteProfile(ctx, token, csrf, scope, in.ID, in.Generation, in.Confirmation, in.Revision, in.Password)
	case "GET /api/owner/profiles":
		result, err = p.host.Profiles(ctx, token, csrf)
	case "POST /api/client-context/select":
		var in struct {
			ProfileID string `json:"profileId"`
		}
		if !decode(w, r, &in) {
			return
		}
		result, err = p.host.SelectProfile(ctx, token, csrf, scope, in.ProfileID)
	case "POST /api/client-context/resume":
		var in struct {
			ContextID string `json:"contextId"`
			Confirm   bool   `json:"confirm"`
		}
		if !decode(w, r, &in) {
			return
		}
		if !in.Confirm {
			fail(w, 400, "confirmation_required")
			return
		}
		result, err = p.host.ResumeContext(ctx, token, csrf, in.ContextID)
	case "GET /api/owner/sessions":
		result, err = p.host.Inventory(token, csrf)
	case "DELETE /api/owner/session":
		err = p.host.Logout(token, csrf)
		if err == nil {
			http.SetCookie(w, &http.Cookie{Name: p.cookie, Path: "/", MaxAge: -1, Expires: time.Unix(1, 0), Secure: p.protected, HttpOnly: true, SameSite: http.SameSiteStrictMode})
		}
	case "POST /api/owner/revoke":
		var in struct {
			Password  string `json:"password"`
			SessionID string `json:"sessionId"`
			All       bool   `json:"all"`
		}
		if !decode(w, r, &in) {
			return
		}
		if in.All == (in.SessionID != "") {
			fail(w, 400, "invalid_revocation")
			return
		}
		err = p.host.Revoke(ctx, token, csrf, in.Password, in.SessionID, in.All)
	case "POST /api/client-context":
		var in struct {
			ProfileID string `json:"profileId"`
		}
		if !decode(w, r, &in) {
			return
		}
		result, err = p.host.OpenContext(ctx, token, csrf, in.ProfileID)
	case "DELETE /api/client-context":
		err = p.host.CloseContext(ctx, token, csrf, r.Header.Get("X-Portfolio-Context"))
	case "GET /api/profile", "PATCH /api/profile":

		var profile core.Profile
		if r.Method == "GET" {
			profile, err = p.host.ReadProfile(ctx, token, csrf, scope)
		} else {
			var in struct {
				Name     string `json:"name"`
				Revision int64  `json:"revision"`
			}
			if !decode(w, r, &in) {
				return
			}
			profile, err = p.host.RenameProfile(ctx, token, csrf, scope, in.Name, in.Revision)
		}
		if errors.Is(err, core.ErrConflict) && profile.ID != "" {
			reply(w, 409, map[string]any{"error": "revision_changed", "current": profile})
			return
		}
		result = profile
	case "GET /api/changes":
		cursor, e := strconv.ParseUint(r.Header.Get("X-Portfolio-Cursor"), 10, 64)
		if e != nil {
			fail(w, 400, "invalid_cursor")
			return
		}
		result, err = p.host.Changes(ctx, token, csrf, scope, cursor)
	default:
		if primaryNative(r.URL.Path) || route == "POST /api/profiles" {
			p.native(w, r, token, csrf, scope)
			return
		}
		fail(w, 404, "unknown_operation")
		return
	}
	if err != nil {
		primaryError(w, err)
		return
	}
	if result == nil {
		w.WriteHeader(204)
		return
	}
	reply(w, 200, result)
}

func primaryError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, primary.ErrSession), errors.Is(err, primary.ErrLogin):
		fail(w, 401, "authentication_required")
	case errors.Is(err, primary.ErrRate), errors.Is(err, primary.ErrCapacity), errors.Is(err, core.ErrCapacity):
		fail(w, 429, "limit_reached")
	case errors.Is(err, primary.ErrContext), errors.Is(err, core.ErrOwnership):
		fail(w, 403, "scope_denied")
	case errors.Is(err, primary.ErrMaintenance), errors.Is(err, core.ErrRecoveryRestart):
		fail(w, 503, "profile_maintenance")
	case errors.Is(err, primary.ErrRetry):
		fail(w, 409, "retry_key_conflict")
	case errors.Is(err, core.ErrConflict):
		fail(w, 409, "generation_changed")
	case errors.Is(err, core.ErrEnvironment):
		fail(w, 409, "environment_conflict")
	case errors.Is(err, core.ErrInvalid):
		fail(w, 400, "invalid_input")
	default:
		fail(w, 500, "operation_unavailable")
	}
}

func (p *PrimaryAPI) authReply(w http.ResponseWriter, r *http.Request, csrf, id string) {
	installation, owner, err := p.host.Identity(r.Context())
	if err != nil {
		primaryError(w, err)
		return
	}
	reply(w, 200, map[string]string{"csrf": csrf, "sessionId": id, "installationId": installation, "ownerId": owner})
}
