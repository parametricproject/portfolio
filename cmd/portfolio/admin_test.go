// SPDX-License-Identifier: Apache-2.0
package main

import (
	"context"
	"errors"
	"portfolio/internal/storage"
	"strings"
	"testing"
)

func TestLocalCredentialRecovery(t *testing.T) {
	ctx := context.Background()
	home := t.TempDir()
	init := []string{"owner-init", "--data-home", home}
	initial := "disposable original phrase"
	replacement := "disposable replacement phrase"
	if err := ownerAdmin(ctx, init, strings.NewReader(initial+"\n")); err != nil {
		t.Fatal(err)
	}
	if err := ownerAdmin(ctx, init, strings.NewReader(replacement)); !errors.Is(err, storage.ErrOwnerCredential) {
		t.Fatal(err)
	}
	s, id, err := storage.Open(ctx, home)
	if err != nil {
		t.Fatal(err)
	}
	v, err := s.VerifyOwnerPassword(ctx, initial)
	if err != nil || v != 1 {
		t.Fatal(v, err)
	}
	if _, err = s.Rename(ctx, id, "Preserved", 1); err != nil {
		t.Fatal(err)
	}
	if err = s.Close(); err != nil {
		t.Fatal(err)
	}
	if err = ownerAdmin(ctx, []string{"owner-reset", "--data-home", home}, strings.NewReader(replacement)); err != nil {
		t.Fatal(err)
	}
	s, selected, err := storage.Open(ctx, home)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if _, err = s.VerifyOwnerPassword(ctx, initial); !errors.Is(err, storage.ErrOwnerCredential) {
		t.Fatal(err)
	}
	v, err = s.VerifyOwnerPassword(ctx, replacement)
	if err != nil || v != 2 {
		t.Fatal(v, err)
	}
	p, err := s.Read(ctx, selected)
	if err != nil || p.ID != id || p.Name != "Preserved" {
		t.Fatal(p, err)
	}
}
