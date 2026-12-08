// SPDX-License-Identifier: Apache-2.0
package localhttp

import (
	"context"
	"crypto/sha256"
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"portfolio/internal/core"
	"portfolio/internal/primary"
)

type formTicket struct {
	session [32]byte
	csrf    string
	scope   core.ClientContext
	expires time.Time
}

func (p *PrimaryAPI) nativeTicket(w http.ResponseWriter, r *http.Request, token, csrf string, scope core.ClientContext) {
	if _, err := p.host.Changes(r.Context(), token, csrf, scope, 0); err != nil {
		primaryError(w, err)
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	session := sha256.Sum256([]byte(token))
	active := 0
	for key, t := range p.tickets {
		if !time.Now().Before(t.expires) {
			delete(p.tickets, key)
			continue
		}
		if t.session == session {
			active++
		}
	}
	if active >= 4 || len(p.tickets) >= 128 {
		fail(w, 429, "limit_reached")
		return
	}
	value := secret()
	p.tickets[sha256.Sum256([]byte(value))] = formTicket{session, csrf, scope, time.Now().Add(time.Minute)}
	reply(w, 200, map[string]string{"ticket": value})
}

func (p *PrimaryAPI) consumeForm(w http.ResponseWriter, r *http.Request, token string) (formTicket, bool) {
	if r.Header.Get("Content-Type") != "application/x-www-form-urlencoded" {
		fail(w, 415, "form_required")
		return formTicket{}, false
	}
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 256))
	if err != nil {
		fail(w, 400, "invalid_ticket")
		return formTicket{}, false
	}
	values, err := url.ParseQuery(string(raw))
	if err != nil || len(values) != 1 || len(values["ticket"]) != 1 {
		fail(w, 400, "invalid_ticket")
		return formTicket{}, false
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	key := sha256.Sum256([]byte(values.Get("ticket")))
	t, ok := p.tickets[key]
	if !ok || !time.Now().Before(t.expires) || t.session != sha256.Sum256([]byte(token)) {
		fail(w, 401, "session_required")
		return formTicket{}, false
	}
	delete(p.tickets, key)
	return t, true
}

func stageInput(ctx context.Context, input io.Reader, limit int64) (*os.File, []byte, error) {
	file, err := os.CreateTemp("", "portfolio-upload-")
	if err != nil {
		return nil, nil, err
	}
	if err = os.Remove(file.Name()); err != nil {
		file.Close()
		return nil, nil, err
	}
	hash := sha256.New()
	n, err := io.Copy(io.MultiWriter(file, hash), io.LimitReader(input, limit+1))
	if err == nil && n > limit {
		err = core.ErrCapacity
	}
	if err == nil {
		err = ctx.Err()
	}
	if err == nil {
		_, err = file.Seek(0, io.SeekStart)
	}
	if err != nil {
		file.Close()
		return nil, nil, err
	}
	return file, hash.Sum(nil), nil
}

func transferError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, core.ErrSpace):
		fail(w, 507, "insufficient_space")
	case errors.Is(err, core.ErrCapacity):
		fail(w, 413, "capacity_exceeded")
	case errors.Is(err, core.ErrArchive):
		fail(w, 400, "invalid_archive")
	case errors.Is(err, core.ErrSourceMissing), errors.Is(err, core.ErrSourceUnavailable):
		fail(w, 404, "source_unavailable")
	default:
		primaryError(w, err)
	}
}

func (p *PrimaryAPI) bulk(w http.ResponseWriter, r *http.Request, token, csrf string, scope core.ClientContext) {
	ctx, release, err := p.host.BeginTransfer(r.Context(), token, csrf, scope)
	if err != nil {
		primaryError(w, err)
		return
	}
	defer release()
	ctl := http.NewResponseController(w)
	deadline, _ := ctx.Deadline()
	_ = ctl.SetReadDeadline(deadline)
	_ = ctl.SetWriteDeadline(deadline)
	done := make(chan struct{})
	stop := context.AfterFunc(ctx, func() { defer close(done); _ = ctl.SetReadDeadline(time.Now()); _ = ctl.SetWriteDeadline(time.Now()) })
	watching := true
	defer func() {
		if watching && !stop() {
			<-done
		}
	}()
	var result any
	var file *os.File
	switch {
	case r.Method == "POST" && r.URL.Path == "/api/media/import":
		if r.Header.Get("Content-Type") != "application/octet-stream" {
			fail(w, 415, "binary_required")
			return
		}
		key := r.Header.Get("Idempotency-Key")
		if key == "" {
			fail(w, 400, "retry_key_required")
			return
		}
		var hash []byte
		file, hash, err = stageInput(ctx, r.Body, core.ManagedLimit)
		if err != nil {
			break
		}
		defer file.Close()
		name, parent := r.URL.Query().Get("name"), r.URL.Query().Get("parentId")
		var out primary.Reply
		out, err = p.host.Execute(ctx, token, csrf, scope, key, "import/"+url.QueryEscape(parent)+"/"+url.QueryEscape(name), hash, true, func(m *core.Menu) primary.Reply {
			item, e := m.ImportMedia(ctx, name, parent, file)
			b := &jsonResponse{header: make(http.Header), status: 200}
			if e != nil {
				transferError(b, e)
			} else {
				reply(b, 200, item)
			}
			return primary.Reply{Status: b.status, Body: b.body.Bytes()}
		})
		if err == nil {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(out.Status)
			_, _ = w.Write(out.Body)
			return
		}
	case r.Method == "POST" && (r.URL.Path == "/api/recovery/inspect" || r.URL.Path == "/api/recovery/rollback-info"):
		rollback := r.URL.Path == "/api/recovery/rollback-info"
		if !rollback {
			if r.Header.Get("Content-Type") != "application/zip" {
				fail(w, 415, "zip_required")
				return
			}
		}
		result, err = p.host.Inspect(ctx, token, csrf, scope, r.Body, rollback)
	case r.Method == "POST" && (r.URL.Path == "/api/recovery/restore" || r.URL.Path == "/api/recovery/rollback"):
		var in struct{ Ticket, Confirmation, Password string }
		if !decode(w, r, &in) {
			return
		}
		// Activation cancels outstanding transfers on the replaced profile. The
		// already authenticated confirmation is an administrative command itself.
		if !stop() {
			<-done
		}
		watching = false
		err = p.host.Confirm(r.Context(), token, csrf, scope, in.Password, in.Ticket, in.Confirmation, r.URL.Path == "/api/recovery/rollback")
		if err == nil {
			w.WriteHeader(204)
			return
		}
	case r.Method == "POST" && (r.URL.Path == "/api/recovery/export" || r.URL.Path == "/api/recovery/download"):
		err = p.host.Snapshot(ctx, token, csrf, scope, func(m *core.Menu) error { var e error; file, e = m.StageExport(ctx); return e })
		if err == nil {
			w.Header().Set("Content-Type", "application/zip")
			w.Header().Set("Content-Disposition", `attachment; filename="portfolio-profile.zip"`)
		}
	case r.Method == "GET" && strings.HasPrefix(r.URL.Path, "/api/media/file/"):
		err = p.host.WithClient(ctx, token, csrf, scope, func(m *core.Menu) error {
			var e error
			file, _, e = m.OpenMedia(ctx, strings.TrimPrefix(r.URL.Path, "/api/media/file/"))
			return e
		})
		if err == nil {
			w.Header().Set("Content-Type", "application/octet-stream")
			w.Header().Set("Content-Disposition", "attachment")
		}
	case r.Method == "GET" && strings.HasPrefix(r.URL.Path, "/api/media/preview/"):
		var data []byte
		err = p.host.WithClient(ctx, token, csrf, scope, func(m *core.Menu) error {
			v, e := m.MediaPreview(ctx, strings.TrimPrefix(r.URL.Path, "/api/media/preview/"))
			if e == nil {
				data = v.PNG
				w.Header().Set("X-Image-Width", strconv.Itoa(v.Width))
				w.Header().Set("X-Image-Height", strconv.Itoa(v.Height))
			}
			return e
		})
		if err == nil && ctx.Err() == nil {
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write(data)
			return
		}
	case r.Method == "GET" && r.URL.Path == "/api/media/capacity":
		err = p.host.WithClient(ctx, token, csrf, scope, func(m *core.Menu) error {
			n, e := m.MediaCapacity(ctx)
			result = map[string]int64{"used": n, "limit": 4 << 30}
			return e
		})
	case r.Method == "POST" && r.URL.Path == "/api/recovery/status":
		err = p.host.WithClient(ctx, token, csrf, scope, func(m *core.Menu) error { var e error; result, e = m.RecoveryStatus(ctx); return e })
	default:
		fail(w, 404, "unknown_operation")
		return
	}
	if err != nil {
		transferError(w, err)
		return
	}
	if file != nil && (r.URL.Path == "/api/recovery/export" || r.URL.Path == "/api/recovery/download" || strings.HasPrefix(r.URL.Path, "/api/media/file/")) {
		defer file.Close()
		info, e := file.Stat()
		if e != nil {
			fail(w, 500, "transfer_failed")
			return
		}
		w.Header().Set("Content-Length", strconv.FormatInt(info.Size(), 10))
		buf := make([]byte, 64<<10)
		for ctx.Err() == nil {
			n, e := file.Read(buf)
			if n > 0 {
				if _, writeErr := w.Write(buf[:n]); writeErr != nil {
					return
				}
			}
			if e != nil {
				return
			}
		}
		return
	}
	if ctx.Err() != nil {
		fail(w, 401, "session_required")
		return
	}
	reply(w, 200, result)
}
