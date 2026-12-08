// SPDX-License-Identifier: Apache-2.0
package localhttp

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"portfolio/internal/core"
	"portfolio/internal/primary"
	"portfolio/internal/storage"
)

// Exercise exactly the HTTP routes and cookie/CSRF scope used by the browser.
// All requests run in memory against a disposable installation.
func TestPrimaryRetryDownloadAndGeneration(t *testing.T) {
	const site = "https://portfolio.home"
	ctx := context.Background()
	store, id, err := storage.Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	const password = "local disposable media credential"
	if err = store.SetOwnerPassword(ctx, password, false); err != nil {
		t.Fatal(err)
	}
	host := primary.New(store)
	api, err := NewPrimaryAPI(host, site)
	if err != nil {
		t.Fatal(err)
	}
	login, err := host.Login(ctx, password)
	if err != nil {
		t.Fatal(err)
	}
	scope, err := host.OpenContext(ctx, login.Token, login.CSRF, id)
	if err != nil {
		t.Fatal(err)
	}
	var key string
	send := func(method, path, kind string, input io.Reader, want int) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, site+path, input)
		r.AddCookie(&http.Cookie{Name: primaryCookie, Value: login.Token})
		for k, v := range map[string]string{"Origin": site, "Content-Type": kind, "X-Portfolio-CSRF": login.CSRF, "X-Portfolio-Context": scope.ContextID, "X-Portfolio-Profile": scope.ProfileID, "X-Portfolio-Generation": scope.Generation, "Idempotency-Key": key} {
			r.Header.Set(k, v)
		}
		w := httptest.NewRecorder()
		api.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("%s returned %d, wanted %d: %.160s", path, w.Code, want, w.Body.Bytes())
		}
		return w
	}
	key = "41863367-0df3-42b2-b684-4cef792331ba"
	const upload = "/api/media/import?name=sample.bin"
	file := send("POST", upload, "application/octet-stream", strings.NewReader("original"), 200).Body.Bytes()
	var source struct{ ID string }
	if err = json.Unmarshal(file, &source); err != nil || source.ID == "" {
		t.Fatal("missing file identity", err)
	}
	again := send("POST", upload, "application/octet-stream", strings.NewReader("original"), 200)
	if !bytes.Equal(file, again.Body.Bytes()) {
		t.Fatal("retry changed the imported file")
	}
	send("POST", upload, "application/octet-stream", strings.NewReader("different"), 409)
	read := "/api/media/file/" + source.ID
	if send("GET", read, "", nil, 200).Body.String() != "original" {
		t.Fatal("download changed bytes")
	}
	var tickets [2]struct{ Ticket string }
	for i := range tickets {
		w := send("POST", "/api/recovery/download-ticket", "", nil, 200)
		if json.Unmarshal(w.Body.Bytes(), &tickets[i]) != nil || tickets[i].Ticket == "" {
			t.Fatal("missing ticket")
		}
	}
	form := func(ticket string, want int) *httptest.ResponseRecorder {
		return send("POST", "/api/recovery/download", "application/x-www-form-urlencoded", strings.NewReader("ticket="+ticket), want)
	}
	backup := form(tickets[0].Ticket, 200)
	form(tickets[0].Ticket, 401)
	preview := send("POST", "/api/recovery/inspect", "application/zip", backup.Body, 200)
	var detail core.RecoveryPreview
	if err = json.Unmarshal(preview.Body.Bytes(), &detail); err != nil {
		t.Fatal(err)
	}
	state, err := host.Changes(ctx, login.Token, login.CSRF, scope, 0)
	if err != nil || !state.ReplacementPreview {
		t.Fatal("missing recovery advisory", err)
	}
	confirmation, _ := json.Marshal(map[string]string{"ticket": detail.Ticket, "confirmation": detail.Name, "password": password})
	send("POST", "/api/recovery/restore", "application/json", bytes.NewReader(confirmation), 204)
	form(tickets[1].Ticket, 409)
	send("GET", read, "", nil, 409)
	scope, err = host.ResumeContext(ctx, login.Token, login.CSRF, scope.ContextID)
	if err != nil {
		t.Fatal(err)
	}
	if send("GET", read, "", nil, 200).Body.String() != "original" {
		t.Fatal("restored bytes changed")
	}
	if err = host.Logout(login.Token, login.CSRF); err != nil {
		t.Fatal(err)
	}
	send("GET", read, "", nil, 401)
}

type pausedReader struct {
	started chan struct{}
	resume  chan struct{}
	io.Reader
}

func (p *pausedReader) Read(b []byte) (int, error) {
	select {
	case <-p.started:
	default:
		close(p.started)
		<-p.resume
	}
	return p.Reader.Read(b)
}

type pausedWriter struct {
	*httptest.ResponseRecorder
	started chan struct{}
	resume  chan struct{}
}

func (p *pausedWriter) Write(b []byte) (int, error) {
	n, err := p.ResponseRecorder.Write(b)
	select {
	case <-p.started:
	default:
		close(p.started)
		<-p.resume
	}
	return n, err
}

func TestRevokeDuringManagedStreams(t *testing.T) {
	ctx := context.Background()
	store, id, err := storage.Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	const password = "owner stream test password"
	if err = store.SetOwnerPassword(ctx, password, false); err != nil {
		t.Fatal(err)
	}
	host := primary.New(store)
	owner, err := host.Login(ctx, password)
	if err != nil {
		t.Fatal(err)
	}
	device, err := host.Login(ctx, password)
	if err != nil {
		t.Fatal(err)
	}
	scope, err := host.OpenContext(ctx, device.Token, device.CSRF, id)
	if err != nil {
		t.Fatal(err)
	}
	payload := bytes.Repeat([]byte("k"), 512<<10)
	source, err := store.ImportMedia(ctx, id, "existing.bin", "", bytes.NewReader(payload))
	if err != nil {
		t.Fatal(err)
	}
	api, err := NewPrimaryAPI(host, "https://primary.home")
	if err != nil {
		t.Fatal(err)
	}
	call := func(method, path string, input io.Reader, w http.ResponseWriter) {
		r := httptest.NewRequest(method, "https://primary.home"+path, input)
		r.AddCookie(&http.Cookie{Name: primaryCookie, Value: device.Token})
		for k, v := range map[string]string{"Origin": "https://primary.home", "X-Portfolio-CSRF": device.CSRF, "X-Portfolio-Context": scope.ContextID, "X-Portfolio-Profile": id, "X-Portfolio-Generation": scope.Generation, "Content-Type": "application/octet-stream", "Idempotency-Key": "41863367-0df3-42b2-b684-4cef792331ba"} {
			r.Header.Set(k, v)
		}
		api.ServeHTTP(w, r)
	}
	in := &pausedReader{make(chan struct{}), make(chan struct{}), bytes.NewReader(payload)}
	out := &pausedWriter{httptest.NewRecorder(), make(chan struct{}), make(chan struct{})}
	upload := httptest.NewRecorder()
	done := make(chan struct{}, 2)
	go func() { call("POST", "/api/media/import?name=interrupted.bin", in, upload); done <- struct{}{} }()
	go func() { call("GET", "/api/media/file/"+source.ID, nil, out); done <- struct{}{} }()
	<-in.started
	<-out.started
	err = host.Revoke(ctx, owner.Token, owner.CSRF, password, device.SessionID, false)
	close(in.resume)
	close(out.resume)
	<-done
	<-done
	if err != nil {
		t.Fatal(err)
	}
	if upload.Code < 400 || out.Body.Len() == 0 || out.Body.Len() >= len(payload) {
		t.Fatal("revocation failed to interrupt both streams", upload.Code, out.Body.Len())
	}
	sources, err := store.Sources(ctx, id)
	if err != nil || len(sources) != 1 || sources[0].ID != source.ID {
		t.Fatal("uncommitted upload changed the source inventory", sources, err)
	}
	denied := httptest.NewRecorder()
	call("GET", "/api/media/file/"+source.ID, nil, denied)
	if denied.Code != 401 {
		t.Fatal(denied.Code)
	}
}

func TestRevocationWhileArchiveInspectionWaitsOnUploader(t *testing.T) {
	ctx := context.Background()
	s, id, err := storage.Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	const password = "local archive revocation password"
	if err = s.SetOwnerPassword(ctx, password, false); err != nil {
		t.Fatal(err)
	}
	h := primary.New(s)
	a, err := h.Login(ctx, password)
	if err != nil {
		t.Fatal(err)
	}
	b, err := h.Login(ctx, password)
	if err != nil {
		t.Fatal(err)
	}
	one, err := h.OpenContext(ctx, a.Token, a.CSRF, id)
	if err != nil {
		t.Fatal(err)
	}
	two, err := h.OpenContext(ctx, b.Token, b.CSRF, id)
	if err != nil {
		t.Fatal(err)
	}
	var zip bytes.Buffer
	if err = s.ExportProfile(ctx, id, &zip); err != nil {
		t.Fatal(err)
	}
	stream, release, err := h.BeginTransfer(ctx, a.Token, a.CSRF, one)
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	input := &pausedReader{make(chan struct{}), make(chan struct{}), &zip}
	done := make(chan error, 1)
	go func() { _, e := h.Inspect(stream, a.Token, a.CSRF, one, input, false); done <- e }()
	<-input.started
	// The inspection cannot finish until this client releases its reader.
	// Progress here proves it holds neither dispatch nor revocation ownership.
	if _, err = h.ReadProfile(ctx, b.Token, b.CSRF, two); err != nil {
		t.Fatal(err)
	}
	if err = h.Revoke(ctx, b.Token, b.CSRF, password, a.SessionID, false); err != nil {
		t.Fatal(err)
	}
	close(input.resume)
	if err = <-done; err == nil {
		t.Fatal("revoked inspection produced a ticket")
	}
	change, err := h.Changes(ctx, b.Token, b.CSRF, two, 0)
	if err != nil || change.ReplacementPreview {
		t.Fatal(change, err)
	}
}
