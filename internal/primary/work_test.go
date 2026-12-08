// SPDX-License-Identifier: Apache-2.0
package primary

import (
	"context"
	"errors"
	"portfolio/internal/core"
	"portfolio/internal/storage"
	"testing"
	"time"
)

func TestSavedWorkTransferAndSessionIndependence(t *testing.T) {
	ctx := context.Background()
	store, profile, err := storage.Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	const password = "disposable work recovery owner"
	if err = store.SetOwnerPassword(ctx, password, false); err != nil {
		t.Fatal(err)
	}
	h := New(store)
	clock := time.Now()
	h.now = func() time.Time { return clock }
	a, err := h.LoginDevice(ctx, password, true, false, core.DeviceInfo{DeviceLabel: "Shared desk", DeviceDescription: "Linux · Firefox"})
	if err != nil {
		t.Fatal(err)
	}
	b, err := h.LoginDevice(ctx, password, true, true, core.DeviceInfo{DeviceLabel: "Shared desk", DeviceDescription: "Linux · Firefox"})
	if err != nil {
		t.Fatal(err)
	}
	scope, err := h.OpenContext(ctx, a.Token, a.CSRF, profile)
	if err != nil {
		t.Fatal(err)
	}
	other, err := h.OpenContext(ctx, b.Token, b.CSRF, profile)
	if err != nil {
		t.Fatal(err)
	}
	hint := core.WorkLocation{ProjectName: "Writing", WorkspaceName: "Notes"}
	if err = h.UpdateWork(ctx, a.Token, a.CSRF, scope, hint); err != nil {
		t.Fatal(err)
	}
	if err = h.UpdateWork(ctx, b.Token, b.CSRF, scope, hint); !errors.Is(err, ErrContext) {
		t.Fatal("foreign work accepted", err)
	}
	if _, err = h.ResumeContext(ctx, b.Token, b.CSRF, scope.ContextID); !errors.Is(err, ErrContext) {
		t.Fatal("active claim", err)
	}
	clock = clock.Add(60 * time.Second)
	if _, err = h.Changes(ctx, a.Token, a.CSRF, scope, 0); err != nil {
		t.Fatal(err)
	}
	clock = clock.Add(45 * time.Second)
	rows, err := h.WorkList(ctx, b.Token, b.CSRF)
	if err != nil || len(rows) != 2 {
		t.Fatal(rows, err)
	}
	for _, row := range rows {
		if row.ContextID == scope.ContextID && (row.Available || row.WorkLocation != hint || row.Generation != scope.Generation) {
			t.Fatal(row)
		}
	}
	if _, err = h.ResumeContext(ctx, b.Token, b.CSRF, scope.ContextID); !errors.Is(err, ErrContext) {
		t.Fatal("ignored refreshed lease", err)
	}
	_, finish, err := h.BeginTransfer(ctx, a.Token, a.CSRF, scope)
	if err != nil {
		t.Fatal(err)
	}
	clock = clock.Add(95 * time.Second)
	if _, err = h.ResumeContext(ctx, b.Token, b.CSRF, scope.ContextID); !errors.Is(err, ErrContext) {
		t.Fatal("active transfer", err)
	}
	finish()
	if _, err = h.ResumeContext(ctx, b.Token, b.CSRF, scope.ContextID); err != nil {
		t.Fatal(err)
	}
	if _, err = h.ReadProfile(ctx, a.Token, a.CSRF, scope); !errors.Is(err, ErrContext) {
		t.Fatal("former holder still owns work", err)
	}
	if err = h.CheckSession(a.Token, a.CSRF); err != nil {
		t.Fatal("unrelated authentication revoked", err)
	}
	if err = h.Park(ctx, b.Token, b.CSRF, scope); err != nil {
		t.Fatal(err)
	}
	if _, err = h.ReadProfile(ctx, b.Token, b.CSRF, other); err != nil {
		t.Fatal(err)
	}
	if _, err = h.ResumeContext(ctx, a.Token, a.CSRF, scope.ContextID); err != nil {
		t.Fatal(err)
	}
	if err = h.DescribeDevice(ctx, a.Token, a.CSRF, "bad\nname"); !errors.Is(err, core.ErrInvalid) {
		t.Fatal(err)
	}
	if err = h.DescribeDevice(ctx, a.Token, a.CSRF, "Writing desk"); err != nil {
		t.Fatal(err)
	}
	inventory, err := h.Inventory(a.Token, a.CSRF)
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range inventory {
		if row.Current && (row.DeviceLabel != "Writing desk" || row.DeviceDescription != "Linux · Firefox") {
			t.Fatal(row)
		}
	}
	if err = h.CheckSession(a.SessionID, a.CSRF); !errors.Is(err, ErrSession) {
		t.Fatal("management ID accepted as cookie", err)
	}
}
