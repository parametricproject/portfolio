// SPDX-License-Identifier: Apache-2.0
package primary

import (
	"context"
	"errors"
	"portfolio/internal/core"
)

func (h *Host) Initialized(ctx context.Context) (bool, error) { return h.store.OwnerInitialized(ctx) }

func (h *Host) Setup(ctx context.Context, credential, password string) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	if err := h.reserveAttempt(); err != nil {
		return err
	}
	err := h.store.ClaimOwner(ctx, credential, password)
	if err != nil && !errors.Is(err, core.ErrInvalid) {
		return ErrLogin
	}
	return err
}

func (h *Host) Identity(ctx context.Context) (string, string, error) { return h.store.Identity(ctx) }

func (h *Host) Policy(ctx context.Context) (core.SessionPolicy, error) {
	return h.store.SessionPolicy(ctx)
}

// Fresh orders sensitive administration against logout and revocation under
// the same lock as dispatch. The action must not call back into the host.
func (h *Host) Fresh(ctx context.Context, token, csrf, password string, action func() error) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	if _, err := h.sessionLocked(token, csrf); err != nil {
		return err
	}
	if err := h.verifyLocked(ctx, password); err != nil {
		return err
	}
	return action()
}
func (h *Host) ChangePassword(ctx context.Context, token, csrf, password, replacement string) error {
	return h.Fresh(ctx, token, csrf, password, func() error {
		if err := h.store.SetOwnerPassword(ctx, replacement, true); err != nil {
			return err
		}
		for k := range h.sessions {
			h.dropSession(k)
		}
		return nil
	})
}
func (h *Host) ChangePolicy(ctx context.Context, token, csrf, password string, p core.SessionPolicy) error {
	return h.Fresh(ctx, token, csrf, password, func() error { return h.store.SaveSessionPolicy(ctx, p) })
}
