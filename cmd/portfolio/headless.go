// SPDX-License-Identifier: Apache-2.0
package main

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"portfolio/internal/localhttp"
	"portfolio/internal/primary"
	"portfolio/internal/storage"
)

func runHeadless(ctx context.Context, args []string, log io.Writer) error {
	https := len(args) == 5 && args[3] == "--https-config"
	if (len(args) != 3 && !https) || args[1] != "--data-home" || !filepath.IsAbs(args[2]) {
		return errors.New("usage: portfolio host --data-home ABSOLUTE_PATH [--https-config ABSOLUTE_PATH]")
	}
	s, _, err := storage.OpenExisting(ctx, args[2])
	if err != nil {
		return fmt.Errorf("open existing installation: check the expected storage mount, mapped ownership, SELinux label and free space: %w", err)
	}
	defer s.Close()
	required, err := s.HTTPSRequired(ctx)
	if err != nil {
		return err
	}
	if required && !https {
		return errors.New("HTTPS was activated: restore protected HTTPS configuration or use stopped-host allow-http recovery")
	}
	host := primary.New(s)
	if err = host.Ready(ctx); err != nil {
		return err
	}
	origin := os.Getenv("PORTFOLIO_HTTP_ORIGIN")
	if origin == "" {
		origin = "http://portfolio.local:8188"
	}
	u, err := url.Parse(origin)
	if err != nil || u.Scheme != "http" {
		return errors.New("PORTFOLIO_HTTP_ORIGIN must be a canonical http origin")
	}
	api, err := localhttp.NewPrimaryAPI(host, origin)
	if err != nil {
		return err
	}
	address := os.Getenv("PORTFOLIO_HTTP_LISTEN")
	if address == "" {
		address = "0.0.0.0:8188"
	}
	var lc net.ListenConfig
	httpListener, err := lc.Listen(ctx, "tcp", address)
	if err != nil {
		return fmt.Errorf("open HTTP port (check address and port conflicts): %w", err)
	}
	defer httpListener.Close()
	jobs, cancel := context.WithCancel(ctx)
	defer cancel()
	type endpoint struct {
		listener net.Listener
		cfg      *tls.Config
		handler  http.Handler
	}
	endpoints := []endpoint{{httpListener, nil, api}}
	if https {
		c, cfg, manager, err := primary.LoadCertificateManager(args[4])
		if err != nil {
			return err
		}
		secure, err := localhttp.NewPrimaryAPI(host, c.Origin)
		if err != nil {
			return err
		}
		secure.Certificates = manager
		listener, err := lc.Listen(ctx, "tcp", c.Listen)
		if err != nil {
			return fmt.Errorf("open HTTPS port: %w", err)
		}
		defer listener.Close()
		if err = s.RequireHTTPS(ctx, true); err != nil {
			return err
		}
		endpoints[0].handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Cache-Control", "no-store")
			if r.Host != u.Host || (r.Method != "GET" && r.Method != "HEAD") || r.URL.Path != "/" || r.URL.RawQuery != "" {
				http.Error(w, "Open the configured HTTPS origin.", 403)
				return
			}
			http.Redirect(w, r, c.Origin+"/", http.StatusSeeOther)
		})
		endpoints = append(endpoints, endpoint{listener, cfg, secure})
	}
	results := make(chan error, len(endpoints))
	for _, ep := range endpoints {
		go func() { results <- localhttp.ServePrimary(jobs, ep.listener, ep.cfg, ep.handler) }()
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		host.RunScheduler(jobs, func(_ int64, e error) {
			if e != nil {
				fmt.Fprintln(log, "Profile scheduling check failed.")
			}
		})
	}()
	transport := "HTTP"
	if https {
		transport = "HTTPS; HTTP redirect-only"
	}
	fmt.Fprintf(log, "Portfolio PI-REV-01-R2 scheduler ready. Existing installation opened; storage and configuration validated; registry schema %d -> 9; active profile schema 26 ready; transport %s.\n", s.StartingRegistryVersion(), transport)
	err = <-results
	cancel()
	for range len(endpoints) - 1 {
		if e := <-results; err == nil {
			err = e
		}
	}
	<-done
	return err
}
