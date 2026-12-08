// SPDX-License-Identifier: Apache-2.0
package primary

import (
	"bytes"
	"context"
	"errors"
	"portfolio/internal/core"
	"portfolio/internal/storage"
	"testing"
)

func TestSnapshotIsolationAndRevocation(t *testing.T) {
	ctx := context.Background()
	store, id, e := storage.Open(ctx, t.TempDir())
	if e != nil {
		t.Fatal(e)
	}
	defer store.Close()
	const password = "test snapshot owner phrase"
	if e = store.SetOwnerPassword(ctx, password, false); e != nil {
		t.Fatal(e)
	}
	other, e := store.Create(ctx, "Independent")
	if e != nil {
		t.Fatal(e)
	}
	h := New(store)
	auth, e := h.Login(ctx, password)
	if e != nil {
		t.Fatal(e)
	}
	login, e := h.Login(ctx, password)
	if e != nil {
		t.Fatal(e)
	}
	scope, e := h.OpenContext(ctx, auth.Token, auth.CSRF, id)
	if e != nil {
		t.Fatal(e)
	}
	peer, e := h.OpenContext(ctx, login.Token, login.CSRF, other.ID)
	if e != nil {
		t.Fatal(e)
	}
	stream, release, e := h.BeginTransfer(ctx, auth.Token, auth.CSRF, scope)
	if e != nil {
		t.Fatal(e)
	}
	defer release()
	started := make(chan struct{})
	done := make(chan error, 1)
	go func() {
		done <- h.Snapshot(stream, auth.Token, auth.CSRF, scope, func(*core.Menu) error { close(started); <-stream.Done(); return stream.Err() })
	}()
	<-started
	if _, e = h.RenameProfile(ctx, auth.Token, auth.CSRF, scope, "Frozen", 1); !errors.Is(e, ErrMaintenance) {
		t.Fatal(e)
	}
	if _, e = h.RenameProfile(ctx, login.Token, login.CSRF, peer, "Available", 1); e != nil {
		t.Fatal(e)
	}
	if e = h.Revoke(ctx, login.Token, login.CSRF, password, auth.SessionID, false); e != nil {
		t.Fatal(e)
	}
	if e = <-done; !errors.Is(e, context.Canceled) {
		t.Fatal(e)
	}
	if _, e = h.ReadProfile(ctx, auth.Token, auth.CSRF, scope); !errors.Is(e, ErrSession) {
		t.Fatal(e)
	}
}

type delayedActivation struct {
	*storage.Store
	started chan struct{}
	resume  chan struct{}
}

func (s *delayedActivation) ConfirmForContext(ctx context.Context, scope core.ClientContext, session, ticket, name string, rollback bool) (string, error) {
	close(s.started)
	select {
	case <-s.resume:
	case <-ctx.Done():
		return "", ctx.Err()
	}
	return s.Store.ConfirmForContext(ctx, scope, session, ticket, name, rollback)
}
func TestGenerationActivationAllowsPeerAndRevocation(t *testing.T) {
	ctx := context.Background()
	s, id, err := storage.Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	const phrase = "maintenance test credential"
	if err = s.SetOwnerPassword(ctx, phrase, false); err != nil {
		t.Fatal(err)
	}
	other, err := s.Create(ctx, "Peer")
	if err != nil {
		t.Fatal(err)
	}
	block := &delayedActivation{s, make(chan struct{}), make(chan struct{})}
	h := New(block)
	a, err := h.Login(ctx, phrase)
	if err != nil {
		t.Fatal(err)
	}
	b, err := h.Login(ctx, phrase)
	if err != nil {
		t.Fatal(err)
	}
	target, err := h.OpenContext(ctx, a.Token, a.CSRF, id)
	if err != nil {
		t.Fatal(err)
	}
	watch, err := h.OpenContext(ctx, b.Token, b.CSRF, id)
	if err != nil {
		t.Fatal(err)
	}
	peer, err := h.OpenContext(ctx, b.Token, b.CSRF, other.ID)
	if err != nil {
		t.Fatal(err)
	}
	var archive bytes.Buffer
	if err = s.ExportProfile(ctx, id, &archive); err != nil {
		t.Fatal(err)
	}
	ticket, err := h.Inspect(ctx, a.Token, a.CSRF, target, &archive, false)
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- h.Confirm(ctx, a.Token, a.CSRF, target, phrase, ticket.Ticket, ticket.Name, false) }()
	<-block.started
	defer close(block.resume)
	if _, err = h.Changes(ctx, b.Token, b.CSRF, watch, 0); !errors.Is(err, ErrMaintenance) {
		t.Fatal(err)
	}
	if _, err = h.RenameProfile(ctx, b.Token, b.CSRF, watch, "Fence", 1); !errors.Is(err, ErrMaintenance) {
		t.Fatal(err)
	}
	if _, err = h.RenameProfile(ctx, b.Token, b.CSRF, peer, "Peer continues", 1); err != nil {
		t.Fatal(err)
	}
	if _, err = h.OpenContext(ctx, b.Token, b.CSRF, id); !errors.Is(err, ErrMaintenance) {
		t.Fatal(err)
	}
	if _, err = h.ResumeContext(ctx, b.Token, b.CSRF, watch.ContextID); !errors.Is(err, ErrMaintenance) {
		t.Fatal(err)
	}
	profiles, err := h.Profiles(ctx, b.Token, b.CSRF)
	if err != nil || len(profiles) != 1 || profiles[0].ID != peer.ProfileID {
		t.Fatal(profiles, err)
	}
	_, err = h.Execute(ctx, b.Token, b.CSRF, peer, "", "GET /api/settings", nil, false, func(menu *core.Menu) Reply {
		settings, e := menu.Settings(ctx)
		if e != nil || len(settings.Profiles) != 1 || settings.Profiles[0].ID != peer.ProfileID {
			t.Fatal(settings, e)
		}
		return Reply{Status: 200}
	})
	if err != nil {
		t.Fatal(err)
	}
	if err = h.Revoke(ctx, b.Token, b.CSRF, phrase, a.SessionID, false); err != nil {
		t.Fatal(err)
	}
	if err = <-done; !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if _, err = h.ReadProfile(ctx, b.Token, b.CSRF, watch); err != nil {
		t.Fatal(err)
	}
}
