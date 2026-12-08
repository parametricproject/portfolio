package localhttp

import (
	"context"
	"errors"
	"net"
	"net/http"
	"time"
)

// Serve drains active requests before the caller closes profile storage.
func Serve(ctx context.Context, listener net.Listener, handler *Server) error {
	defer handler.Invalidate()
	srv := &http.Server{
		Handler:           handler,
		ReadHeaderTimeout: 3 * time.Second,
		ReadTimeout:       8 * time.Second,
		WriteTimeout:      12 * time.Second,
		IdleTimeout:       30 * time.Second,
		MaxHeaderBytes:    8192,
	}
	done := make(chan error, 1)
	go func() { done <- srv.Serve(listener) }()
	select {
	case err := <-done:
		return err
	case <-handler.stop:
	case <-ctx.Done():
	}
	handler.Invalidate()
	drain, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := srv.Shutdown(drain); err != nil {
		srv.Close()
		return err
	}
	err := <-done
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
}
