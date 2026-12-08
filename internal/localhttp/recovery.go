package localhttp

import (
	"context"
	"errors"
	"net/http"
	"portfolio/internal/core"
	"strings"
	"time"
)

func (s *Server) serveRecovery(w http.ResponseWriter, r *http.Request) {
	if r.Method != "POST" {
		fail(w, 405, "method_denied")
		return
	}
	// Bulk transfers and integrity checks need a longer, still bounded deadline
	// than the small JSON routes. Authorization and origin checks already ran.
	deadline := time.Now().Add(30 * time.Minute)
	ctl := http.NewResponseController(w)
	_ = ctl.SetReadDeadline(deadline)
	_ = ctl.SetWriteDeadline(deadline)
	ctx, cancel := context.WithDeadline(r.Context(), deadline)
	defer cancel()
	var result any
	var err error
	switch strings.TrimPrefix(r.URL.Path, "/api/recovery/") {
	case "download-ticket":
		var scope core.ClientContext
		scope, err = s.menu.ClientContext(ctx, s.contextID)
		if err != nil {
			break
		}
		s.mu.Lock()
		s.downloadScope = scope
		s.downloadTicket = secret()
		s.downloadUntil = time.Now().Add(time.Minute)
		result = map[string]string{"ticket": s.downloadTicket}
		s.mu.Unlock()
	case "inspect":
		if r.Header.Get("Content-Type") != "application/zip" {
			fail(w, 415, "zip_required")
			return
		}
		var p core.RecoveryPreview
		p, err = s.menu.InspectProfile(ctx, http.MaxBytesReader(w, r.Body, (4<<30)+(32<<20)))
		s.rememberTicket("restore", p.Ticket)
		result = p
	case "status":
		result, err = s.menu.RecoveryStatus(ctx)
	case "rollback-info":
		var p *core.RecoveryPreview
		p, err = s.menu.RollbackInfo(ctx)
		s.rememberTicket("rollback", "")
		if p != nil {
			s.rememberTicket("rollback", p.Ticket)
		}
		result = p
	case "restore", "rollback":
		var in struct {
			Ticket       string `json:"ticket"`
			Confirmation string `json:"confirmation"`
		}
		if !decode(w, r, &in) {
			return
		}
		if !equal(s.recoveryTickets[strings.TrimPrefix(r.URL.Path, "/api/recovery/")], in.Ticket) {
			fail(w, 409, "recovery_conflict")
			return
		}
		err = s.menu.RestoreProfile(ctx, in.Ticket, in.Confirmation)
		if err == nil {
			s.invalidateSession()
			w.WriteHeader(204)
			return
		}
	default:
		fail(w, 404, "unknown_operation")
		return
	}
	switch {
	case err == nil:
		reply(w, 200, result)
	case errors.Is(err, core.ErrRecoveryRestart):
		s.invalidateSession()
		fail(w, 503, "restart_for_recovery")
		s.stopOnce.Do(func() { close(s.stop) })
	case errors.Is(err, core.ErrSpace):
		fail(w, 507, "insufficient_storage")
	case errors.Is(err, core.ErrCapacity):
		fail(w, 413, "capacity_exceeded")
	case errors.Is(err, core.ErrConflict), errors.Is(err, core.ErrEnvironment):
		fail(w, 409, "recovery_conflict")
	case errors.Is(err, core.ErrArchive):
		fail(w, 400, "invalid_archive")
	default:
		fail(w, 422, "recovery_failed")
	}
}

func (s *Server) rememberTicket(op, ticket string) {
	if s.recoveryTickets == nil {
		s.recoveryTickets = map[string]string{}
	}
	s.recoveryTickets[op] = ticket
}
