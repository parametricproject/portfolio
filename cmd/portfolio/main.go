package main

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"

	"portfolio/frontend"
	"portfolio/internal/core"
	"portfolio/internal/localhttp"
	"portfolio/internal/primary"
	"portfolio/internal/storage"
)

func dataHome() (string, error) {
	if home := os.Getenv("XDG_DATA_HOME"); filepath.IsAbs(home) {
		return home, nil
	}
	dir, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, ".local", "share"), nil
}

func run(ctx context.Context) error {
	home, err := dataHome()
	if err != nil {
		return err
	}
	tty, err := os.OpenFile("/dev/tty", os.O_WRONLY, 0)
	if err != nil {
		return errors.New("start Portfolio in an interactive terminal to receive the launch code")
	}
	defer tty.Close()
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return err
	}
	defer listener.Close()
	store, id, err := storage.Open(ctx, home)
	if err != nil {
		return fmt.Errorf("open local profile: %w", err)
	}
	defer store.Close()
	menu := core.NewMenu(id, store)
	handler, code := localhttp.New(listener.Addr().String(), menu, frontend.Files())
	if _, err = fmt.Fprintf(tty, "Open http://%s/\nOne-time code (5 minutes): %s\nUse Ctrl+C to close Portfolio.\n", listener.Addr(), code); err != nil {
		return err
	}
	schedulerCtx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		menu.RunScheduler(schedulerCtx, func(count int64, err error) {
			if err != nil {
				fmt.Fprintln(tty, "Reminder scheduler could not check this profile. Retrying.")
				return
			}
			fmt.Fprintf(tty, "\aPortfolio: %d new alert(s). Open alerts in the Persistent Overlay.\n", count)
		})
	}()
	defer func() { cancel(); <-done }()
	return localhttp.Serve(ctx, listener, handler)
}

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	var err error
	if len(os.Args) > 1 && os.Args[1] == "host" {
		err = runHeadless(ctx, os.Args[1:], os.Stderr)
	} else if len(os.Args) == 4 && (os.Args[1] == "setup-code" || os.Args[1] == "allow-http") && os.Args[2] == "--data-home" && filepath.IsAbs(os.Args[3]) {
		err = hostControl(ctx, os.Args[1], os.Args[3], os.Stdout)
	} else if len(os.Args) == 4 && os.Args[1] == "check-https-config" && os.Args[2] == "--file" {
		_, _, _, err = primary.LoadCertificateManager(os.Args[3])
		if err == nil {
			fmt.Fprintln(os.Stderr, "HTTPS configuration validated.")
		}
	} else if len(os.Args) > 1 {
		info, statErr := os.Stdin.Stat()
		if statErr != nil {
			err = statErr
		} else if info.Mode()&os.ModeCharDevice != 0 {
			err = errors.New("supply the owner password through a private file or pipe")
		} else {
			err = ownerAdmin(ctx, os.Args[1:], os.Stdin)
		}
	} else {
		err = run(ctx)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
