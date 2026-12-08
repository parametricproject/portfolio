// SPDX-License-Identifier: Apache-2.0
package storage

import (
	"bytes"
	"context"
	"errors"
	"portfolio/internal/core"
	"testing"
	"time"
)

func TestIndependentRecoveryTickets(t *testing.T) {
	ctx := context.Background()
	s, id, err := Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	gen, err := s.Generation(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	a := core.ClientContext{ProfileID: id, ContextID: "a", Generation: gen}
	b := a
	b.ContextID = "b"
	var archive bytes.Buffer
	if err = s.ExportProfile(ctx, id, &archive); err != nil {
		t.Fatal(err)
	}
	preview := func(scope core.ClientContext, session string) *core.RecoveryPreview {
		t.Helper()
		p, e := s.PreviewForContext(ctx, scope, session, bytes.NewReader(archive.Bytes()), false)
		if e != nil {
			t.Fatal(e)
		}
		return p
	}
	x, y := preview(a, "first"), preview(b, "second")
	if _, err = s.ConfirmForContext(ctx, a, "first", y.Ticket, y.Name, false); !errors.Is(err, core.ErrConflict) {
		t.Fatal(err)
	}
	if _, err = s.ConfirmForContext(ctx, b, "new-session", y.Ticket, y.Name, false); !errors.Is(err, core.ErrConflict) {
		t.Fatal(err)
	}
	if _, err = s.ConfirmForContext(ctx, a, "first", x.Ticket, x.Name, false); err != nil {
		t.Fatal(err)
	}
	if _, err = s.ConfirmForContext(ctx, b, "second", y.Ticket, y.Name, false); !errors.Is(err, core.ErrConflict) {
		t.Fatal(err)
	}
	if err = s.PruneRecovery(time.Now().Add(6 * time.Minute)); err != nil || len(s.clientTickets) != 0 {
		t.Fatal(err)
	}
}
