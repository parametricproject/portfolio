// SPDX-License-Identifier: Apache-2.0
package primary

import (
	"context"
	"errors"
	"fmt"
	"portfolio/internal/core"
	"portfolio/internal/storage"
	"testing"
)

func TestInactiveTabRecoveryAndProfileRemoval(t *testing.T) {
	ctx := context.Background()
	store, initial, err := storage.Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	const password = "disposable context owner password"
	if err = store.SetOwnerPassword(ctx, password, false); err != nil {
		t.Fatal(err)
	}
	second, err := store.Create(ctx, "Second")
	if err != nil {
		t.Fatal(err)
	}
	h := New(store)
	login := func() Login {
		a, e := h.Login(ctx, password)
		if e != nil {
			t.Fatal(e)
		}
		return a
	}
	a := login()
	scope, err := h.OpenContext(ctx, a.Token, a.CSRF, second.ID)
	if err != nil {
		t.Fatal(err)
	}
	var pending core.Project
	err = h.WithClient(ctx, a.Token, a.CSRF, scope, func(m *core.Menu) error { p, e := m.CreateProject(ctx, "Unpublished"); pending = p; return e })
	if err != nil {
		t.Fatal(err)
	}
	if err = h.Logout(a.Token, a.CSRF); err != nil {
		t.Fatal(err)
	}
	b := login()
	list, err := h.InactiveContexts(ctx, b.Token, b.CSRF)
	if err != nil || len(list) != 1 || list[0].ContextID != scope.ContextID {
		t.Fatal(list, err)
	}
	if err = h.ForgetInactive(ctx, b.Token, b.CSRF, scope.ContextID, password); !errors.Is(err, core.ErrEnvironment) {
		t.Fatal("forgot unpublished Project", err)
	}
	resumed, err := h.ResumeContext(ctx, b.Token, b.CSRF, scope.ContextID)
	if err != nil || resumed != scope {
		t.Fatal(resumed, err)
	}
	if _, err = h.SelectProfile(ctx, b.Token, b.CSRF, resumed, initial); !errors.Is(err, core.ErrEnvironment) {
		t.Fatal("switched away from pending initiation", err)
	}
	err = h.WithClient(ctx, b.Token, b.CSRF, resumed, func(m *core.Menu) error {
		snap, e := m.Projects(ctx)
		if e != nil {
			return e
		}
		if snap.ActiveProject == nil || snap.ActiveProject.ID != pending.ID {
			t.Fatal("lost initiation")
		}
		_, e = m.ReturnFromProject(ctx, pending.ID, snap.Environment.Revision, true)
		return e
	})
	if err != nil {
		t.Fatal(err)
	}
	initialProfile, err := store.Read(ctx, initial)
	if err != nil {
		t.Fatal(err)
	}
	gen, err := store.Generation(ctx, initial)
	if err != nil {
		t.Fatal(err)
	}
	if err = h.DeleteProfile(ctx, b.Token, b.CSRF, resumed, initial, "stale", initialProfile.Name, initialProfile.Revision, password); !errors.Is(err, core.ErrConflict) {
		t.Fatal(err)
	}
	if err = h.DeleteProfile(ctx, b.Token, b.CSRF, resumed, initial, gen, initialProfile.Name, initialProfile.Revision, password); err != nil {
		t.Fatal(err)
	}
	profiles, err := h.Profiles(ctx, b.Token, b.CSRF)
	if err != nil || len(profiles) != 1 || profiles[0].ID != second.ID {
		t.Fatal(profiles, err)
	}
	if err = h.Logout(b.Token, b.CSRF); err != nil {
		t.Fatal(err)
	}
	c := login()
	if err = h.ForgetInactive(ctx, c.Token, c.CSRF, scope.ContextID, password); err != nil {
		t.Fatal(err)
	}
	list, err = h.InactiveContexts(ctx, c.Token, c.CSRF)
	if err != nil || len(list) != 0 {
		t.Fatal(list, err)
	}
}

func TestOwnerCanReclaimFullDurableContextRegistry(t *testing.T) {
	ctx := context.Background()
	s, id, err := storage.Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	const password = "local context limit fixture"
	if err = s.SetOwnerPassword(ctx, password, false); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 512; i++ {
		if err = s.RegisterContext(ctx, fmt.Sprintf("old-tab-%03d", i), id); err != nil {
			t.Fatal(i, err)
		}
	}
	h := New(s)
	a, err := h.Login(ctx, password)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = h.OpenContext(ctx, a.Token, a.CSRF, id); !errors.Is(err, core.ErrCapacity) {
		t.Fatal(err)
	}
	list, err := h.InactiveContexts(ctx, a.Token, a.CSRF)
	if err != nil || len(list) != 512 {
		t.Fatal(len(list), err)
	}
	if err = h.ForgetInactive(ctx, a.Token, a.CSRF, list[0].ContextID, password); err != nil {
		t.Fatal(err)
	}
	if _, err = h.OpenContext(ctx, a.Token, a.CSRF, id); err != nil {
		t.Fatal(err)
	}
}
