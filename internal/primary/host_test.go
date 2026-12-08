// SPDX-License-Identifier: Apache-2.0
package primary

import (
	"bytes"
	"context"
	"errors"
	"portfolio/internal/core"
	"portfolio/internal/storage"
	"sync"
	"testing"
	"time"
)

func TestOwnerSessionsAndProfileFences(t *testing.T) {
	ctx := context.Background()
	s, initial, err := storage.Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	const password = "a disposable owner phrase"
	if err = s.SetOwnerPassword(ctx, password, false); err != nil {
		t.Fatal(err)
	}
	second, err := s.Create(ctx, "Other")
	if err != nil {
		t.Fatal(err)
	}
	h := New(s)
	login := func() Login {
		t.Helper()
		v, e := h.Login(ctx, password)
		if e != nil {
			t.Fatal(e)
		}
		return v
	}
	a, b := login(), login()
	open := func(l Login, id string) core.ClientContext {
		t.Helper()
		scope, e := h.OpenContext(ctx, l.Token, l.CSRF, id)
		if e != nil {
			t.Fatal(e)
		}
		return scope
	}
	first := open(a, initial)
	other := open(b, second.ID)
	shared := open(b, initial)
	read := func(l Login, scope core.ClientContext, want error) {
		t.Helper()
		p, e := h.ReadProfile(ctx, l.Token, l.CSRF, scope)
		if !errors.Is(e, want) || e == nil && p.ID != scope.ProfileID {
			t.Fatal(p, e)
		}
	}
	read(a, first, nil)
	read(b, other, nil)
	read(a, other, ErrContext)
	read(b, first, ErrContext)
	forged := first
	forged.ProfileID = second.ID
	read(a, forged, ErrContext)
	var wg sync.WaitGroup
	type outcome struct {
		p   core.Profile
		err error
	}
	outcomes := make(chan outcome, 2)
	for _, client := range []struct {
		login Login
		scope core.ClientContext
		name  string
	}{{a, first, "Client A"}, {b, shared, "Client B"}} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			p, e := h.RenameProfile(ctx, client.login.Token, client.login.CSRF, client.scope, client.name, 1)
			outcomes <- outcome{p, e}
		}()
	}
	wg.Wait()
	x, y := <-outcomes, <-outcomes
	if x.p != y.p || x.p.Revision != 2 || !(x.err == nil && errors.Is(y.err, core.ErrConflict) || y.err == nil && errors.Is(x.err, core.ErrConflict)) {
		t.Fatal(x, y)
	}
	if e := h.Logout(a.Token, a.CSRF); e != nil {
		t.Fatal(e)
	}
	read(a, first, ErrSession)
	read(b, shared, nil)
	var archive bytes.Buffer
	if e := s.ExportProfile(ctx, initial, &archive); e != nil {
		t.Fatal(e)
	}
	preview, e := s.InspectProfile(ctx, initial, &archive)
	if e != nil {
		t.Fatal(e)
	}
	if e = s.RestoreProfile(ctx, initial, preview.Ticket, preview.Name); e != nil {
		t.Fatal(e)
	}
	read(b, shared, core.ErrConflict)
	read(b, other, nil)
	h.now = func() time.Time { return b.Expires }
	read(b, other, ErrSession)
}

func TestTransportPolicyAndRestart(t *testing.T) {
	ctx := context.Background()
	store, _, err := storage.Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	const pw = "disposable transport policy password"
	if err = store.SetOwnerPassword(ctx, pw, false); err != nil {
		t.Fatal(err)
	}
	host := New(store)
	now := time.Now()
	host.now = func() time.Time { return now }
	for _, tc := range []struct {
		protected, remember bool
		hours               int
	}{{false, false, 8}, {true, false, 24}, {true, true, 720}} {
		s, err := host.LoginTransport(ctx, pw, tc.protected, tc.remember)
		if err != nil || s.Expires.Sub(now) != time.Duration(tc.hours)*time.Hour {
			t.Fatal(tc, err)
		}
		fresh := New(store)
		if !errors.Is(fresh.CheckSession(s.Token, s.CSRF), ErrSession) {
			t.Fatal("session survived restart")
		}
		now = s.Expires
		if !errors.Is(host.CheckSession(s.Token, s.CSRF), ErrSession) {
			t.Fatal("deadline extended")
		}
	}
}
