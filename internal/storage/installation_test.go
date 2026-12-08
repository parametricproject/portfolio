// SPDX-License-Identifier: Apache-2.0
package storage

import (
	"context"
	"os"
	"path/filepath"
	"portfolio/internal/core"
	"sync"
	"sync/atomic"
	"testing"
)

func TestSetupGrantAndIdentity(t *testing.T) {
	ctx := context.Background()
	home := t.TempDir()
	s, _, err := Open(ctx, home)
	if err != nil {
		t.Fatal(err)
	}
	installation, owner, err := s.Identity(ctx)
	if err != nil || owner == installation || !uuid7.MatchString(owner) || !uuid7.MatchString(installation) {
		t.Fatal("distinct UUIDs required", err)
	}
	issue := func() string {
		t.Helper()
		c, e := s.IssueSetup(ctx)
		if e != nil {
			t.Fatal(e)
		}
		return c
	}
	expired := issue()
	if _, err = s.reg.Exec("UPDATE setup_grant SET expires=0"); err != nil {
		t.Fatal(err)
	}
	const pw = "my synthetic owner passphrase"
	if s.ClaimOwner(ctx, expired, pw) == nil {
		t.Fatal("expired grant accepted")
	}
	superseded := issue()
	grant := issue()
	if s.ClaimOwner(ctx, superseded, pw) == nil || s.ClaimOwner(ctx, grant, "short") == nil {
		t.Fatal("invalid claim accepted")
	}
	var won atomic.Int32
	var wg sync.WaitGroup
	for range 4 {
		wg.Go(func() {
			if s.ClaimOwner(ctx, grant, pw) == nil {
				won.Add(1)
			}
		})
	}
	wg.Wait()
	if won.Load() != 1 {
		t.Fatalf("successful claims %d", won.Load())
	}
	if _, err = s.IssueSetup(ctx); err == nil {
		t.Fatal("reopened initialized owner")
	}
	p := core.SessionPolicy{HTTPHours: 2, ProtectedHours: 12, RememberedHours: 48}
	if err = s.SaveSessionPolicy(ctx, p); err != nil {
		t.Fatal(err)
	}
	if err = s.RequireHTTPS(ctx, true); err != nil {
		t.Fatal(err)
	}
	if err = s.Close(); err != nil {
		t.Fatal(err)
	}
	s, _, err = Open(ctx, home)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if a, b, e := s.Identity(ctx); a != installation || b != owner || e != nil {
		t.Fatal("identity changed", e)
	}
	if stored, e := s.SessionPolicy(ctx); e != nil || stored != p {
		t.Fatal(stored, e)
	}
	if required, e := s.HTTPSRequired(ctx); !required || e != nil {
		t.Fatal("lost transport preference", e)
	}
}

func TestServiceRefusesUninitializedStorage(t *testing.T) {
	root := t.TempDir()
	if _, _, err := OpenExisting(context.Background(), root); err == nil {
		t.Fatal("empty storage accepted")
	}
	if _, err := os.Stat(filepath.Join(root, "portfolio")); !os.IsNotExist(err) {
		t.Fatal("service created storage")
	}
}
