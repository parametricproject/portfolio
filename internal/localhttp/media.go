package localhttp

import (
	"errors"
	"io"
	"net/http"
	"portfolio/internal/core"
	"strconv"
	"strings"
)

func (s *Server) serveMedia(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	op := strings.TrimPrefix(r.URL.Path, "/api/media/")
	var err error
	switch {
	case op == "import" && r.Method == "POST":
		if r.Header.Get("Content-Type") != "application/octet-stream" {
			fail(w, 415, "binary_required")
			return
		}
		if r.ContentLength > core.ManagedLimit {
			fail(w, 413, "capacity_exceeded")
			return
		}
		var item core.NativeSource
		item, err = s.menu.ImportMedia(ctx, r.URL.Query().Get("name"), r.URL.Query().Get("parentId"), r.Body)
		if err == nil {
			reply(w, 200, item)
			return
		}
	case op == "capacity" && r.Method == "GET":
		var n int64
		n, err = s.menu.MediaCapacity(ctx)
		if err == nil {
			reply(w, 200, map[string]int64{"used": n, "limit": 4 << 30})
			return
		}
	case strings.HasPrefix(op, "file/") && r.Method == "GET":
		f, item, e := s.menu.OpenMedia(ctx, strings.TrimPrefix(op, "file/"))
		err = e
		if err == nil {
			defer f.Close()
			w.Header().Set("Content-Type", "application/octet-stream")
			w.Header().Set("Content-Disposition", "attachment")
			w.Header().Set("Content-Length", strconv.FormatInt(item.Size, 10))
			io.Copy(w, f)
			return
		}
	case strings.HasPrefix(op, "preview/") && r.Method == "GET":
		p, e := s.menu.MediaPreview(ctx, strings.TrimPrefix(op, "preview/"))
		err = e
		if err == nil {
			w.Header().Set("Content-Type", "image/png")
			w.Header().Set("X-Image-Width", strconv.Itoa(p.Width))
			w.Header().Set("X-Image-Height", strconv.Itoa(p.Height))
			w.Write(p.PNG)
			return
		}
	default:
		fail(w, 404, "unknown_operation")
		return
	}
	switch {
	case errors.Is(err, core.ErrInvalid):
		fail(w, 400, "invalid_source")
	case errors.Is(err, core.ErrCapacity):
		fail(w, 413, "capacity_exceeded")
	case errors.Is(err, core.ErrSpace):
		fail(w, 507, "insufficient_space")
	case errors.Is(err, core.ErrSourceMissing), errors.Is(err, core.ErrSourceUnavailable):
		fail(w, 404, "source_unavailable")
	default:
		fail(w, 500, "media_failed")
	}
}
