// SPDX-License-Identifier: Apache-2.0
package main

import (
	"bytes"
	"context"
	"errors"
	"io"
	"path/filepath"
	"portfolio/internal/storage"
)

// Read a single line from a pipe or a private file. No credential is accepted
// in argv, environment variables, or diagnostic output.
func ownerAdmin(ctx context.Context, args []string, input io.Reader) error {
	if len(args) != 3 || (args[0] != "owner-init" && args[0] != "owner-reset") || args[1] != "--data-home" || !filepath.IsAbs(args[2]) {
		return errors.New("usage: portfolio owner-init|owner-reset --data-home ABSOLUTE_PATH (password on standard input)")
	}
	raw, err := io.ReadAll(io.LimitReader(input, 1027))
	if err != nil {
		return err
	}
	defer clear(raw)
	line := bytes.TrimSuffix(raw, []byte("\n"))
	line = bytes.TrimSuffix(line, []byte("\r"))
	if len(raw) >= 1027 || len(line) > 1024 || bytes.IndexAny(line, "\r\n\x00") >= 0 {
		return errors.New("invalid password input")
	}
	open := storage.Open
	if args[0] == "owner-reset" {
		open = storage.OpenExisting

	}
	s, _, err := open(ctx, args[2])
	if err != nil {
		return err
	}
	defer s.Close()
	return s.SetOwnerPassword(ctx, string(line), args[0] == "owner-reset")
}

func hostControl(ctx context.Context, op, home string, output io.Writer) error {
	open := storage.Open
	if op == "allow-http" {
		open = storage.OpenExisting

	}
	s, _, err := open(ctx, home)
	if err != nil {
		return err
	}
	defer s.Close()
	if op == "allow-http" {
		return s.RequireHTTPS(ctx, false)
	}
	credential, err := s.IssueSetup(ctx)
	if err != nil {
		return err
	}
	_, err = io.WriteString(output, credential+"\n")
	return err
}
