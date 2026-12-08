// SPDX-License-Identifier: Apache-2.0
package primary

import (
	"context"
	"errors"
	"io"
	"portfolio/internal/core"
	"time"
)

type transfer struct {
	contextID string
	profile   string
	cancel    context.CancelFunc
}

func (h *Host) dropSession(key [32]byte) {
	if s := h.sessions[key]; s != nil {
		if s.id == h.activationSession && h.cancelActivation != nil {
			h.cancelActivation()
		}
		for _, t := range s.transfers {
			t.cancel()
		}
	}
	delete(h.sessions, key)
}

func (h *Host) ownLocked(ctx context.Context, token, csrf string, scope core.ClientContext) (*session, error) {
	s, err := h.sessionLocked(token, csrf)
	if err != nil {
		return nil, err
	}
	nav := s.contexts[scope.ContextID]
	if nav == nil || nav.Scope != scope {
		return nil, ErrContext
	}
	s.seen[scope.ContextID] = h.now()
	if h.replacing == scope.ProfileID {
		return nil, ErrMaintenance
	}
	g, err := h.store.Generation(ctx, scope.ProfileID)
	if err != nil {
		return nil, err
	}
	if g != scope.Generation {
		return nil, core.ErrConflict
	}
	return s, ctx.Err()
}

func (h *Host) BeginTransfer(parent context.Context, token, csrf string, scope core.ClientContext) (context.Context, func(), error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	s, err := h.ownLocked(parent, token, csrf, scope)
	if err != nil {
		return nil, nil, err
	}
	total := 0
	for _, other := range h.sessions {
		total += len(other.transfers)
	}
	if total >= 8 || len(s.transfers) >= 2 {
		return nil, nil, ErrCapacity
	}
	deadline := h.now().Add(30 * time.Minute)
	if s.expires.Before(deadline) {
		deadline = s.expires
	}
	ctx, cancel := context.WithDeadline(parent, deadline)
	id := randomID()
	s.transfers[id] = transfer{scope.ContextID, scope.ProfileID, cancel}
	return ctx, func() { cancel(); h.mu.Lock(); delete(s.transfers, id); h.mu.Unlock() }, nil
}

type recoveryNotice struct {
	rollback   bool
	preview    *core.RecoveryPreview
	expires    time.Time
	generation string
}

func (h *Host) Inspect(ctx context.Context, token, csrf string, scope core.ClientContext, input io.Reader, rollback bool) (*core.RecoveryPreview, error) {
	select {
	case h.inspection <- struct{}{}:
		defer func() { <-h.inspection }()
	default:
		return nil, ErrCapacity
	}
	h.mu.Lock()
	_, err := h.ownLocked(ctx, token, csrf, scope)
	if err == nil && rollback {
		h.retainedInspection = scope.ProfileID
	}
	h.mu.Unlock()
	if err != nil {
		return nil, err
	}
	if rollback {
		defer func() { h.mu.Lock(); h.retainedInspection = ""; h.mu.Unlock() }()
	}
	staged, err := h.store.PrepareArchive(ctx, scope, input, rollback)
	if err != nil {
		return nil, err
	}
	if staged != nil {
		defer staged.Close()
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	s, err := h.ownLocked(ctx, token, csrf, scope)
	if err != nil {
		return nil, err
	}
	if h.replacing != "" {
		return nil, ErrMaintenance
	}
	var p *core.RecoveryPreview
	if staged != nil {
		p, err = staged.Admit(ctx, scope, s.id)
	}
	delete(s.inspected, scope.ContextID)
	if err == nil && p != nil {
		var generation string
		if p.Installed {
			generation, err = h.store.Generation(ctx, p.ProfileID)
			if err != nil {
				return nil, err
			}
		}
		s.inspected[scope.ContextID] = recoveryNotice{rollback: rollback, preview: p, expires: h.now().Add(5 * time.Minute), generation: generation}
	}
	return p, err
}

func (h *Host) Confirm(ctx context.Context, token, csrf string, scope core.ClientContext, password, ticket, name string, rollback bool) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	s, err := h.ownLocked(ctx, token, csrf, scope)
	if err != nil {
		return err
	}
	if err = h.verifyLocked(ctx, password); err != nil {
		return err
	}
	notice := s.inspected[scope.ContextID]
	preview := notice.preview
	if preview == nil || preview.Ticket != ticket || !h.now().Before(notice.expires) {
		return core.ErrConflict
	}
	if rollback != notice.rollback || name != preview.Name && (preview.Installed || name != "") {
		return core.ErrConflict
	}
	if h.replacing != "" || h.retainedInspection == preview.ProfileID || h.frozen[preview.ProfileID] {
		return ErrMaintenance
	}
	generation, err := h.store.Generation(ctx, preview.ProfileID)
	if err != nil && !(errors.Is(err, core.ErrOwnership) && !preview.Installed) {
		return err
	}
	if generation != notice.generation {
		return core.ErrConflict
	}
	for _, other := range h.sessions {
		for _, t := range other.transfers {
			if t.profile == preview.ProfileID {
				t.cancel()
			}
		}
	}
	// Fence both the target and registry-wide recovery administration. Other
	// profile handles are independent and revocation can cancel pre-intent work.
	h.replacing = preview.ProfileID
	h.frozen[preview.ProfileID] = true
	activation, cancel := context.WithDeadline(ctx, s.expires)
	h.activationContext = scope.ContextID
	h.activationSession = s.id
	h.cancelActivation = cancel
	func() {
		h.mu.Unlock()
		defer h.mu.Lock()
		_, err = h.store.ConfirmForContext(activation, scope, s.id, ticket, name, rollback)
	}()
	cancel()
	h.cancelActivation = nil
	h.activationContext = ""
	h.activationSession = ""
	delete(h.frozen, h.replacing)
	h.replacing = ""
	if err == nil {
		delete(s.inspected, scope.ContextID)
	}
	if errors.Is(err, core.ErrRecoveryRestart) {
		h.failed = true
		for key := range h.sessions {
			h.dropSession(key)
		}
	}
	return err
}

// RunScheduler shares the dispatch lock with generation activation and signals
// the browsers interested in this profile after its receipts commit.
func (h *Host) RunScheduler(ctx context.Context, report func(int64, error)) {
	core.Schedule(ctx, func(after string, now int64) (string, int64, error) {
		h.mu.Lock()
		defer h.mu.Unlock()
		if h.failed {
			return after, 0, core.ErrRecoveryRestart
		}
		id, n, err := h.store.ScheduleEligible(ctx, after, now, h.frozen)
		if n > 0 && err == nil {
			var generation string
			generation, err = h.store.Generation(ctx, id)
			if err == nil {
				h.publishLocked(id, generation)
			}
		}
		if err == nil && h.replacing == "" {
			err = h.store.PruneRecovery(h.now())
		}
		return id, n, err
	}, report)
}

// Snapshot holds a profile-specific barrier for the archive build. Session
// checks, revocation and work in other profiles can proceed while it runs.
func (h *Host) Snapshot(ctx context.Context, token, csrf string, scope core.ClientContext, build func(*core.Menu) error) error {
	h.mu.Lock()
	if _, err := h.ownLocked(ctx, token, csrf, scope); err != nil {
		h.mu.Unlock()
		return err
	}
	if h.frozen[scope.ProfileID] {
		h.mu.Unlock()
		return ErrMaintenance
	}
	h.frozen[scope.ProfileID] = true
	h.mu.Unlock()
	defer func() { h.mu.Lock(); delete(h.frozen, scope.ProfileID); h.mu.Unlock() }()
	nav := core.ClientNavigation{Scope: scope}
	return h.store.WithProfile(ctx, &nav, build)
}
