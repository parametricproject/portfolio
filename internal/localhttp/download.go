// SPDX-License-Identifier: Apache-2.0
package localhttp

import (
	"context"
	"errors"
	"io"
	"mime"
	"net/http"
	"net/url"
	"portfolio/internal/core"
	"strconv"
	"time"
)

func (s *Server) stopDownloadsLocked() {
	if s.cancelDownloads != nil {
		s.cancelDownloads()
	}
	s.downloadSession = nil
	s.downloadTicket = ""
}

func (s *Server) rotateDownloadsLocked() {
	s.stopDownloadsLocked()
	s.downloadSession, s.cancelDownloads = context.WithDeadline(context.Background(), s.sessionUntil)
}

func (s *Server) downloadArchive(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost || r.URL.RawQuery != "" {
		fail(w, 405, "method_denied")
		return
	}
	ctl := http.NewResponseController(w)
	_ = ctl.SetReadDeadline(time.Now().Add(10 * time.Second))
	var ticket string
	form := r.URL.Path == "/api/recovery/download"
	if form {
		media, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
		if err != nil || media != "application/x-www-form-urlencoded" {
			fail(w, 415, "form_required")
			return
		}
		raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 256))
		if err != nil {
			fail(w, 400, "invalid_ticket")
			return
		}
		values, err := url.ParseQuery(string(raw))
		if err != nil || len(values) != 1 || len(values["ticket"]) != 1 {
			fail(w, 400, "invalid_ticket")
			return
		}
		ticket = values.Get("ticket")
	}
	select {
	case s.exportSlot <- struct{}{}:
		defer func() { <-s.exportSlot }()
	default:
		fail(w, 429, "export_busy")
		return
	}
	s.requests.Lock()
	if !form && !s.authorized(r) {
		s.requests.Unlock()
		fail(w, 401, "session_required")
		return
	}
	s.mu.Lock()
	expected := s.downloadScope
	session := s.downloadSession
	allowed := session != nil && session.Err() == nil
	if form {
		allowed = allowed && time.Now().Before(s.downloadUntil) && equal(s.downloadTicket, ticket)
		if allowed {
			s.downloadTicket = ""
		}
	}
	s.mu.Unlock()
	if allowed && form {
		actual, err := s.menu.ClientContext(r.Context(), s.contextID)
		allowed = err == nil && actual == expected
	}
	if !allowed {
		s.requests.Unlock()
		fail(w, 401, "session_required")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Minute)
	defer cancel()
	stop := context.AfterFunc(session, cancel)
	defer stop()
	deadline, _ := ctx.Deadline()
	_ = ctl.SetWriteDeadline(deadline)
	file, err := s.menu.StageExport(ctx)
	s.requests.Unlock()
	if err != nil {
		switch {
		case errors.Is(err, core.ErrSpace):
			fail(w, 507, "insufficient_storage")
		case errors.Is(err, core.ErrCapacity):
			fail(w, 413, "capacity_exceeded")
		default:
			fail(w, 422, "recovery_failed")
		}
		return
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		fail(w, 500, "recovery_failed")
		return
	}
	if ctx.Err() != nil || session.Err() != nil {
		fail(w, 401, "session_required")
		return
	}
	// Cancel a blocked write when its session expires or the host revokes it.
	done := make(chan struct{})
	stopWrite := context.AfterFunc(ctx, func() { defer close(done); _ = ctl.SetWriteDeadline(time.Now()) })
	defer func() {
		if !stopWrite() {
			<-done
		}
	}()
	w.Header().Set("Content-Length", strconv.FormatInt(info.Size(), 10))
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", `attachment; filename="portfolio-profile.zip"`)
	buffer := make([]byte, 64<<10)
	for ctx.Err() == nil && session.Err() == nil {
		n, err := file.Read(buffer)
		if n > 0 {
			if _, writeErr := w.Write(buffer[:n]); writeErr != nil {
				return
			}
		}
		if err != nil {
			return
		}
	}
}
