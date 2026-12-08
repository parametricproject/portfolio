// SPDX-License-Identifier: Apache-2.0
package localhttp

import (
	"context"
	"crypto/tls"
	"errors"
	"io"
	"log"
	"net"
	"net/http"
	"sync"
	"time"
)

// Limit accepted connections, including clients that never finish TLS or
// an HTTP header. Closing the listener releases a pending admission wait.
type limitedListener struct {
	net.Listener
	slots  chan struct{}
	closed chan struct{}
	once   sync.Once
}

func (l *limitedListener) Close() error {
	l.once.Do(func() { close(l.closed) })
	return l.Listener.Close()
}
func (l *limitedListener) Accept() (net.Conn, error) {
	select {
	case l.slots <- struct{}{}:
	case <-l.closed:
		return nil, net.ErrClosed
	}
	conn, err := l.Listener.Accept()
	if err != nil {
		<-l.slots
		return nil, err
	}
	return &limitedConn{Conn: conn, release: func() { <-l.slots }}, nil
}

type limitedConn struct {
	net.Conn
	once    sync.Once
	release func()
}

func (c *limitedConn) Close() error { err := c.Conn.Close(); c.once.Do(c.release); return err }

// ServePrimaryTLS accepts an already acquired listener, so its full TLS and
// shutdown paths can also run on in-memory connections.
func ServePrimaryTLS(ctx context.Context, listener net.Listener, cfg *tls.Config, handler *PrimaryAPI) error {
	return ServePrimary(ctx, listener, cfg, handler)
}

func ServePrimary(ctx context.Context, listener net.Listener, cfg *tls.Config, handler http.Handler) error {
	bounded := &limitedListener{Listener: listener, slots: make(chan struct{}, 64), closed: make(chan struct{})}
	defer bounded.Close()
	work, cancel := context.WithCancel(ctx)
	defer cancel()
	var active sync.WaitGroup
	srv := &http.Server{
		Handler: handler,
		ConnState: func(_ net.Conn, state http.ConnState) {
			switch state {
			case http.StateNew:
				active.Add(1)
			case http.StateClosed, http.StateHijacked:
				active.Done()
			}
		},
		TLSConfig: cfg, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 15 * time.Second,
		WriteTimeout: 30 * time.Second, IdleTimeout: 30 * time.Second, MaxHeaderBytes: 8192,
		BaseContext: func(net.Listener) context.Context { return work },
		ErrorLog:    log.New(io.Discard, "", 0),
	}
	srv.Protocols = new(http.Protocols)
	srv.Protocols.SetHTTP1(true)
	done := make(chan error, 1)
	go func() {
		if cfg == nil {
			done <- srv.Serve(bounded)
		} else {
			done <- srv.ServeTLS(bounded, "", "")
		}
	}()
	var serveErr error
	select {
	case serveErr = <-done:
	case <-ctx.Done():
	}
	cancel()
	drain, stop := context.WithTimeout(context.Background(), 10*time.Second)
	defer stop()
	if err := srv.Shutdown(drain); err != nil {
		_ = srv.Close()
	}
	if serveErr == nil {
		serveErr = <-done
	}
	active.Wait()
	if errors.Is(serveErr, http.ErrServerClosed) {
		return nil
	}
	return serveErr
}
