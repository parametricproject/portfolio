package localhttp

import (
	"context"
	"net"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"portfolio/frontend"
)

// pipeListener exercises net/http lifecycle without binding a host socket.
type pipeListener struct {
	conns  chan net.Conn
	closed chan struct{}
	once   sync.Once
}

func (l *pipeListener) Accept() (net.Conn, error) {
	select {
	case c := <-l.conns:
		return c, nil
	case <-l.closed:
		return nil, net.ErrClosed
	}
}
func (l *pipeListener) Close() error   { l.once.Do(func() { close(l.closed) }); return nil }
func (l *pipeListener) Addr() net.Addr { return &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1)} }

func TestGracefulShutdown(t *testing.T) {
	for _, mode := range []string{"signal", "menu"} {
		t.Run(mode, func(t *testing.T) { testShutdown(t, mode) })
	}
}
func testShutdown(t *testing.T, mode string) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	l := &pipeListener{conns: make(chan net.Conn), closed: make(chan struct{})}
	s, code := New(host, nil, frontend.Files())
	token := s.exchange(code)
	done := make(chan error, 1)
	go func() { done <- Serve(ctx, l, s) }()
	tr := &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		a, b := net.Pipe()
		select {
		case l.conns <- a:
			return b, nil
		case <-ctx.Done():
			a.Close()
			b.Close()
			return nil, ctx.Err()
		}
	}}
	defer tr.CloseIdleConnections()
	client := http.Client{Transport: tr, Timeout: 3 * time.Second}
	resp, err := client.Get(origin)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatal(resp.StatusCode)
	}
	if mode == "signal" {
		cancel()
	} else {
		r, err := http.NewRequest("POST", origin+"/api/shutdown", strings.NewReader(`{"confirm":true}`))
		if err != nil {
			t.Fatal(err)
		}
		r.Header.Set("Origin", origin)
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Authorization", "Bearer "+token)
		response, err := client.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		response.Body.Close()
		if response.StatusCode != 204 {
			t.Fatal(response.StatusCode)
		}
	}
	select {
	case err = <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(6 * time.Second):
		t.Fatal("did not stop")
	}
	if call(s, "GET", "/api/profile", "", token, "").Code != 401 {
		t.Fatal("session survived shutdown")
	}
	if _, err = l.Accept(); err != net.ErrClosed {
		t.Fatal("listener open")
	}
}
