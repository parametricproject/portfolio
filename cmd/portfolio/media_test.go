package main

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/png"
	"net/http/httptest"
	"portfolio/frontend"
	"portfolio/internal/core"
	"portfolio/internal/localhttp"

	"portfolio/internal/storage"
	"testing"
)

func TestMediaTransport(t *testing.T) {
	ctx := context.Background()
	s, id, err := storage.Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	const host = "127.0.0.1:31415"
	const origin = "http://" + host
	server, code := localhttp.New(host, core.NewMenu(id, s), frontend.Files())
	token := ""
	call := func(method, path, content, src string, data []byte, want int) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, origin+path, bytes.NewReader(data))
		r.Header.Set("Origin", src)
		r.Header.Set("Content-Type", content)
		r.Header.Set("Authorization", "Bearer "+token)
		w := httptest.NewRecorder()
		server.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("%s %d %.90s", path, w.Code, w.Body.Bytes())
		}
		return w
	}
	path := "/api/media/import?name=test.png"
	call("POST", path, "application/octet-stream", origin, nil, 401)
	raw, _ := json.Marshal(map[string]string{"code": code})
	var sess struct{ Token string }
	if err = json.Unmarshal(call("POST", "/api/session", "application/json", origin, raw, 200).Body.Bytes(), &sess); err != nil {
		t.Fatal(err)
	}
	token = sess.Token
	call("POST", path, "application/octet-stream", "https://foreign.invalid", nil, 403)
	call("POST", path, "application/json", origin, nil, 415)
	call("POST", "/api/media/import?name=..%2Fraw", "application/octet-stream", origin, nil, 400)
	var b bytes.Buffer
	if err = png.Encode(&b, image.NewNRGBA(image.Rect(0, 0, 7, 11))); err != nil {
		t.Fatal(err)
	}
	var item core.NativeSource
	if err = json.Unmarshal(call("POST", path, "application/octet-stream", origin, b.Bytes(), 200).Body.Bytes(), &item); err != nil {
		t.Fatal(err)
	}
	prev := call("GET", "/api/media/preview/"+item.ID, "", origin, nil, 200)
	if prev.Header().Get("X-Image-Width") != "7" || prev.Header().Get("X-Image-Height") != "11" || prev.Header().Get("Content-Type") != "image/png" {
		t.Fatal(prev.Header())
	}
	raw = call("GET", "/api/media/file/"+item.ID, "", origin, nil, 200).Body.Bytes()
	if !bytes.Equal(raw, b.Bytes()) {
		t.Fatal("download changed source")
	}
	call("GET", "/api/media/capacity", "", origin, nil, 200)
	call("DELETE", "/api/session", "application/json", origin, []byte(`{"confirm":true}`), 204)
	call("GET", "/api/media/preview/"+item.ID, "", origin, nil, 401)
}
