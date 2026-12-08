// SPDX-License-Identifier: Apache-2.0
package primary

import (
	"context"
	"portfolio/internal/core"
	"sort"
	"time"
)

type SessionInfo struct {
	ID      string    `json:"id"`
	Created time.Time `json:"created"`
	Expires time.Time `json:"expires"`
	core.DeviceInfo
	Current bool `json:"current"`
}

func (h *Host) Inventory(token, csrf string) ([]SessionInfo, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	current, err := h.sessionLocked(token, csrf)
	if err != nil {
		return nil, err
	}
	out := make([]SessionInfo, 0, len(h.sessions))
	for key, s := range h.sessions {
		if !h.now().Before(s.expires) {
			h.dropSession(key)
			continue
		}
		out = append(out, SessionInfo{s.id, s.created, s.expires, s.device, s == current})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, nil
}

func (h *Host) Revoke(ctx context.Context, token, csrf, password, target string, all bool) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	if _, err := h.sessionLocked(token, csrf); err != nil {
		return err
	}
	if err := h.verifyLocked(ctx, password); err != nil {
		return err
	}
	if all {
		for key := range h.sessions {
			h.dropSession(key)
		}
		return nil
	}
	for key, s := range h.sessions {
		if s.id == target {
			h.dropSession(key)
			return nil
		}
	}
	return ErrSession
}

func (h *Host) CloseContext(ctx context.Context, token, csrf, id string) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	s, err := h.sessionLocked(token, csrf)
	if err != nil {
		return err
	}
	if _, ok := s.contexts[id]; !ok {
		return ErrContext
	}
	if h.activationContext == id || h.frozen[s.contexts[id].Scope.ProfileID] {
		return ErrMaintenance
	}
	if err = h.store.DiscardContext(ctx, id); err != nil {
		return err
	}
	for _, t := range s.transfers {
		if t.contextID == id {
			t.cancel()
		}
	}
	delete(s.inspected, id)
	delete(s.seen, id)
	delete(s.contexts, id)
	return nil
}

func (h *Host) Profiles(ctx context.Context, token, csrf string) ([]core.Profile, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if _, err := h.sessionLocked(token, csrf); err != nil {
		return nil, err
	}
	if len(h.frozen) > 0 {
		return h.store.AvailableProfiles(ctx, h.frozen)
	}
	return h.store.List(ctx)
}

func (h *Host) ResumeContext(ctx context.Context, token, csrf, id string) (core.ClientContext, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	s, err := h.sessionLocked(token, csrf)
	if err != nil {
		return core.ClientContext{}, err
	}
	if len(s.contexts) >= maxContexts && s.contexts[id] == nil {
		return core.ClientContext{}, ErrCapacity
	}
	prior := h.workOwner(id)
	if prior != nil && prior != s && !h.releasable(prior, id) {
		return core.ClientContext{}, ErrContext
	}
	profile, err := h.store.ContextProfile(ctx, id)
	if err != nil {
		return core.ClientContext{}, err
	}
	if h.frozen[profile] {
		return core.ClientContext{}, ErrMaintenance
	}
	generation, err := h.store.Generation(ctx, profile)
	if err != nil {
		return core.ClientContext{}, err
	}
	scope := core.ClientContext{ContextID: id, ProfileID: profile, Generation: generation}
	if err = h.store.SaveWorkLocation(ctx, scope, s.device, h.activityTime(), nil); err != nil {
		return core.ClientContext{}, err
	}
	if prior != nil && prior != s {
		detachWork(prior, id)
	}
	s.seen[id] = h.now()
	if nav := s.contexts[id]; nav == nil || nav.Scope != scope {
		s.contexts[id] = &core.ClientNavigation{Scope: scope}
	}
	return scope, nil
}

func (h *Host) SelectProfile(ctx context.Context, token, csrf string, scope core.ClientContext, id string) (core.ClientContext, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	s, err := h.ownLocked(ctx, token, csrf, scope)
	if err != nil {
		return core.ClientContext{}, err
	}
	nav := s.contexts[scope.ContextID]
	if scope.ProfileID == id {
		return scope, nil
	}
	if h.activationContext == scope.ContextID || h.frozen[scope.ProfileID] || h.frozen[id] {
		return core.ClientContext{}, ErrMaintenance
	}
	if nav.Environment.ProjectID != "" {
		return core.ClientContext{}, core.ErrEnvironment
	}
	gen, err := h.store.Generation(ctx, id)
	if err != nil {
		return core.ClientContext{}, err
	}
	if err = h.store.SelectContextProfile(ctx, scope.ContextID, scope.ProfileID, id); err != nil {
		return core.ClientContext{}, err
	}
	for _, t := range s.transfers {
		if t.contextID == scope.ContextID {
			t.cancel()
		}
	}
	delete(s.inspected, scope.ContextID)
	scope.ProfileID = id
	scope.Generation = gen
	*nav = core.ClientNavigation{Scope: scope}
	return scope, nil
}

func (h *Host) liveContextLocked(id string) bool {
	for _, s := range h.sessions {
		if h.now().Before(s.expires) && s.contexts[id] != nil {
			return true
		}
	}
	return false
}
func (h *Host) InactiveContexts(ctx context.Context, token, csrf string) ([]core.ContextBinding, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if _, err := h.sessionLocked(token, csrf); err != nil {
		return nil, err
	}
	all, err := h.store.ContextBindings(ctx)
	if err != nil {
		return nil, err
	}
	out := all[:0]
	for _, b := range all {
		if !h.liveContextLocked(b.ContextID) {
			out = append(out, b)
		}
	}
	return out, nil
}
func (h *Host) ForgetInactive(ctx context.Context, token, csrf, id, password string) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	if _, err := h.sessionLocked(token, csrf); err != nil {
		return err
	}
	owner := h.workOwner(id)
	if owner != nil && !h.releasable(owner, id) {
		return ErrContext
	}
	if err := h.verifyLocked(ctx, password); err != nil {
		return err
	}
	profile, err := h.store.ContextProfile(ctx, id)
	if err != nil {
		return err
	}
	if h.frozen[profile] {
		return ErrMaintenance
	}
	if err = h.store.DiscardContext(ctx, id); err != nil {
		return err
	}
	if owner != nil {
		detachWork(owner, id)
	}
	return nil
}
func (h *Host) DeleteProfile(ctx context.Context, token, csrf string, scope core.ClientContext, id, generation, name string, revision int64, password string) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	if _, err := h.ownLocked(ctx, token, csrf, scope); err != nil {
		return err
	}
	if id == scope.ProfileID || revision < 1 {
		return core.ErrInvalid
	}
	if h.retainedInspection == id || len(h.frozen) > 0 {
		return ErrMaintenance
	}
	for _, s := range h.sessions {
		if !h.now().Before(s.expires) {
			continue
		}
		for _, nav := range s.contexts {
			if nav.Scope.ProfileID == id {
				return core.ErrEnvironment
			}
		}
	}
	actual, err := h.store.Generation(ctx, id)
	if err != nil {
		return err
	}
	if actual != generation {
		return core.ErrConflict
	}
	if err = h.verifyLocked(ctx, password); err != nil {
		return err
	}
	return h.store.DeleteScopedProfile(ctx, id, scope.ProfileID, name, revision)
}
