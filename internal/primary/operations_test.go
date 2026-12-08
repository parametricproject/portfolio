// SPDX-License-Identifier: Apache-2.0
package primary

import (
	"context"
	"errors"
	"portfolio/internal/core"
	"portfolio/internal/storage"
	"testing"
)

func TestCommittedRetryAndScopedCursor(t *testing.T) {
	ctx := context.Background()
	store, id, e := storage.Open(ctx, t.TempDir())
	if e != nil {
		t.Fatal(e)
	}
	defer store.Close()
	const password = "temporary login for test"
	if e = store.SetOwnerPassword(ctx, password, false); e != nil {
		t.Fatal(e)
	}
	h := New(store)
	auth, e := h.Login(ctx, password)
	if e != nil {
		t.Fatal(e)
	}
	a, e := h.OpenContext(ctx, auth.Token, auth.CSRF, id)
	if e != nil {
		t.Fatal(e)
	}
	b, e := h.OpenContext(ctx, auth.Token, auth.CSRF, id)
	if e != nil {
		t.Fatal(e)
	}
	calls := 0
	const key = "41863367-0df3-42b2-b684-4cef792331ba"
	invoke := func(body string) (Reply, error) {
		return h.Execute(ctx, auth.Token, auth.CSRF, a, key, "create-reminder", []byte(body), true, func(m *core.Menu) Reply {
			calls++
			if e := m.ChangeReminder(ctx, core.ReminderChange{Action: "create", Title: body}); e != nil {
				t.Fatal(e)
			}
			return Reply{200, []byte("null")}
		})
	}
	if _, e = invoke("Test"); e != nil {
		t.Fatal(e)
	}
	if _, e = invoke("Test"); e != nil {
		t.Fatal(e)
	}
	if _, e = invoke("Different"); !errors.Is(e, ErrRetry) {
		t.Fatal(e)
	}
	if calls != 1 {
		t.Fatal("duplicate dispatch", calls)
	}
	c, e := h.Changes(ctx, auth.Token, auth.CSRF, b, 0)
	if e != nil || c.Cursor != 1 || !c.Changed || c.Gap {
		t.Fatal(c, e)
	}
	if e = h.WithClient(ctx, auth.Token, auth.CSRF, b, func(m *core.Menu) error {
		rows, e := m.Reminders(ctx)
		if len(rows) != 1 {
			t.Fatal(rows)
		}
		return e
	}); e != nil {
		t.Fatal(e)
	}
}
