// SPDX-License-Identifier: Apache-2.0
package primary

import (
	"context"
	"portfolio/internal/core"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

func validDescription(value string, limit int) bool {
	return utf8.ValidString(value) && utf8.RuneCountInString(value) <= limit && strings.IndexFunc(value, func(r rune) bool { return unicode.IsControl(r) || unicode.Is(unicode.Cf, r) }) < 0
}
func (h *Host) activityTime() string { return h.now().UTC().Format(time.RFC3339) }
func (h *Host) workOwner(id string) *session {
	for _, s := range h.sessions {
		if s.contexts[id] != nil && h.now().Before(s.expires) {
			return s
		}
	}
	return nil
}
func (h *Host) releasable(s *session, id string) bool {
	if h.now().Sub(s.seen[id]) < 90*time.Second || h.activationContext == id || h.frozen[s.contexts[id].Scope.ProfileID] {
		return false
	}
	for _, t := range s.transfers {
		if t.contextID == id {
			return false
		}
	}
	return true
}
func detachWork(s *session, id string) {
	delete(s.seen, id)
	delete(s.contexts, id)
	delete(s.inspected, id)
}
func (h *Host) WorkList(ctx context.Context, token, csrf string) ([]core.SavedWork, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	current, err := h.sessionLocked(token, csrf)
	if err != nil {
		return nil, err
	}
	list, err := h.store.SavedWork(ctx)
	if err != nil {
		return nil, err
	}
	for i, w := range list {
		owner := h.workOwner(w.ContextID)
		list[i].Available = !h.frozen[w.ProfileID] && (owner == nil || owner == current || h.releasable(owner, w.ContextID))
		if owner != nil {
			list[i].DeviceInfo = owner.device
		}
	}
	return list, nil
}
func (h *Host) UpdateWork(ctx context.Context, token, csrf string, scope core.ClientContext, location core.WorkLocation) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	s, err := h.ownLocked(ctx, token, csrf, scope)
	if err != nil {
		return err
	}
	for _, id := range []string{location.ProjectID, location.WorkspaceID, location.FocusID} {
		if !validDescription(id, 64) {
			return core.ErrInvalid
		}
	}
	for _, name := range []string{location.ProjectName, location.WorkspaceName, location.FocusName} {
		if !validDescription(name, 200) {
			return core.ErrInvalid
		}
	}
	return h.store.SaveWorkLocation(ctx, scope, s.device, h.activityTime(), &location)
}
func (h *Host) Park(ctx context.Context, token, csrf string, scope core.ClientContext) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	s, err := h.ownLocked(ctx, token, csrf, scope)
	if err != nil {
		return err
	}
	if h.activationContext == scope.ContextID || h.frozen[scope.ProfileID] {
		return ErrMaintenance
	}
	for _, t := range s.transfers {
		if t.contextID == scope.ContextID {
			return ErrMaintenance
		}
	}
	if err = h.store.SaveWorkLocation(ctx, scope, s.device, h.activityTime(), nil); err != nil {
		return err
	}
	detachWork(s, scope.ContextID)
	return nil
}
func (h *Host) DescribeDevice(ctx context.Context, token, csrf, label string) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	s, err := h.sessionLocked(token, csrf)
	if err != nil {
		return err
	}
	if strings.TrimSpace(label) == "" || !validDescription(label, 80) {
		return core.ErrInvalid
	}
	label = strings.TrimSpace(label)
	ids := make([]string, 0, len(s.contexts))
	for id := range s.contexts {
		ids = append(ids, id)
	}
	if err = h.store.LabelWork(ctx, ids, label); err != nil {
		return err
	}
	s.device.DeviceLabel = label
	return nil
}
