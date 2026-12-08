// SPDX-License-Identifier: Apache-2.0
package localhttp

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/http/httptrace"
	"portfolio/internal/primary"
	"portfolio/internal/storage"
	"strings"
	"testing"
	"time"
)

func TestPrimaryTLSOverMemoryConnection(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	store, id, err := storage.Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	const password = "local test owner credential"
	if err = store.SetOwnerPassword(ctx, password, false); err != nil {
		t.Fatal(err)
	}
	api, err := NewPrimaryAPI(primary.New(store), "https://primary.home")
	if err != nil {
		t.Fatal(err)
	}
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	leaf := &x509.Certificate{SerialNumber: big.NewInt(8), DNSNames: []string{"primary.home"}, NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour), ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}
	raw, err := x509.CreateCertificate(rand.Reader, leaf, leaf, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	cert, err := x509.ParseCertificate(raw)
	if err != nil {
		t.Fatal(err)
	}
	trust := x509.NewCertPool()
	trust.AddCert(cert)
	cfg := &tls.Config{MinVersion: tls.VersionTLS13, Certificates: []tls.Certificate{{Certificate: [][]byte{raw}, PrivateKey: key}}}
	ln := &pipeListener{conns: make(chan net.Conn), closed: make(chan struct{})}
	done := make(chan error, 1)
	go func() { done <- ServePrimaryTLS(ctx, ln, cfg, api); close(done) }()
	transport := &http.Transport{ExpectContinueTimeout: time.Second, TLSClientConfig: &tls.Config{RootCAs: trust, MinVersion: tls.VersionTLS13}, DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		a, b := net.Pipe()
		select {
		case ln.conns <- a:
			return b, nil
		case <-ctx.Done():
			a.Close()
			b.Close()
			return nil, ctx.Err()
		}
	}}
	client := http.Client{Transport: transport, Timeout: 3 * time.Second}
	defer func() {
		transport.CloseIdleConnections()
		cancel()
		if err := <-done; err != nil {
			t.Error(err)
		}
	}()
	for _, test := range []struct {
		path, method, origin string
		want                 int
	}{
		{"/", "GET", "", 200}, {"/readyz", "GET", "", 204}, {"/api/owner/profiles", "GET", "", 401}, {"/api/owner/login", "POST", "https://incorrect.home", 403}, {"/api/owner/login", "POST", "https://primary.home", 200},
	} {
		req, err := http.NewRequest(test.method, "https://primary.home"+test.path, strings.NewReader(`{"password":"`+password+`"}`))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Content-Type", "application/json")
		if test.origin != "" {
			req.Header.Set("Origin", test.origin)
		}
		r, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		io.Copy(io.Discard, r.Body)
		r.Body.Close()
		if r.StatusCode != test.want || r.TLS.Version != tls.VersionTLS13 || len(r.TLS.VerifiedChains) == 0 {
			t.Fatal(test.path, r.StatusCode)
		}
		if r.TLS.CurveID != tls.X25519MLKEM768 {
			t.Fatalf("negotiated group %v", r.TLS.CurveID)
		}
		if test.path == "/api/owner/login" && test.want == 200 && len(r.Cookies()) != 1 {
			t.Fatal("missing owner cookie")
		}
	}

	// 100 Continue is emitted when the authorized handler starts reading.
	// Hold the next upload byte until shutdown has drained the active handler.
	auth, err := api.host.Login(ctx, password)
	if err != nil {
		t.Fatal(err)
	}
	scope, err := api.host.OpenContext(ctx, auth.Token, auth.CSRF, id)
	if err != nil {
		t.Fatal(err)
	}
	reading := make(chan struct{})
	trace := &httptrace.ClientTrace{Got100Continue: func() { close(reading) }}
	reader, writer := io.Pipe()
	defer writer.Close()
	req, err := http.NewRequestWithContext(httptrace.WithClientTrace(context.Background(), trace), "POST", "https://primary.home/api/recovery/inspect", reader)
	if err != nil {
		t.Fatal(err)
	}
	req.AddCookie(&http.Cookie{Name: primaryCookie, Value: auth.Token})
	for k, v := range map[string]string{"Expect": "100-continue", "Origin": "https://primary.home", "Content-Type": "application/zip", "X-Portfolio-CSRF": auth.CSRF, "X-Portfolio-Context": scope.ContextID, "X-Portfolio-Profile": id, "X-Portfolio-Generation": scope.Generation} {
		req.Header.Set(k, v)
	}
	clientDone := make(chan struct{})
	go func() {
		defer close(clientDone)
		r, _ := client.Do(req)
		if r != nil {
			r.Body.Close()
		}
	}()
	select {
	case <-reading:
	case <-time.After(3 * time.Second):
		t.Fatal("upload did not reach authorized staging")
	}
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(4 * time.Second):
		t.Fatal("active upload delayed host shutdown")
	}
	writer.Close()
	<-clientDone
}
