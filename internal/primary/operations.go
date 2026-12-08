// SPDX-License-Identifier: Apache-2.0
package primary

import (
	"context"
	"crypto/sha256"
	"errors"
	"regexp"

	"portfolio/internal/core"
)

var ErrRetry = errors.New("invalid or conflicting retry identity")
var keyPattern = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)

type Reply struct {
	Status int
	Body   []byte
}
type receipt struct {
	digest [32]byte
	reply  Reply
}

// Execute retains a receipt for each attempted keyed command until session
// expiry. Refuse new commands at capacity rather than evict an uncertain one.
func (h *Host) Execute(ctx context.Context, token, csrf string, scope core.ClientContext, key, operation string, body []byte, changed bool, dispatch func(*core.Menu) Reply) (Reply, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	s, err := h.sessionLocked(token, csrf)
	if err != nil {
		return Reply{}, err
	}
	nav := s.contexts[scope.ContextID]
	if nav == nil || nav.Scope != scope {
		return Reply{}, ErrContext
	}
	s.seen[scope.ContextID] = h.now()
	if h.frozen[scope.ProfileID] || operation == "POST /api/profiles" && h.replacing != "" {
		return Reply{}, ErrMaintenance
	}
	var reply Reply
	err = h.store.WithProfile(ctx, nav, func(menu *core.Menu) error {
		if operation == "GET /api/settings" && len(h.frozen) > 0 {
			profiles, err := h.store.AvailableProfiles(ctx, h.frozen)
			if err != nil {
				return err
			}
			menu.UseAvailableProfiles(profiles)
		}
		var hash [32]byte
		if key != "" {
			if !keyPattern.MatchString(key) {
				return ErrRetry
			}
			hash = operationHash(scope, operation, body)
			if prior, ok := s.receipts[key]; ok {
				if hash != prior.digest {
					return ErrRetry
				}
				reply = prior.reply
				return nil
			}
			if len(s.receipts) >= 4096 || s.receiptBytes >= 8<<20 {
				return ErrCapacity
			}
		}
		reply = dispatch(menu)
		if key != "" {
			saved := reply
			if len(saved.Body) > 64<<10 {
				// Large native snapshots are read afresh. The receipt still records
				// whether the original command completed and prohibits repetition.
				if reply.Status >= 200 && reply.Status < 300 {
					saved = Reply{409, []byte(`{"error":"already_committed","resnapshot":true}`)}
				}
			}
			s.receipts[key] = receipt{hash, saved}
			s.receiptBytes += len(saved.Body)
		}
		if reply.Status >= 200 && reply.Status < 300 && changed {
			h.publishLocked(scope.ProfileID, scope.Generation)
		}
		return nil
	})
	return reply, err
}

func operationHash(scope core.ClientContext, op string, body []byte) [32]byte {
	hash := sha256.New()
	for _, value := range []string{scope.ContextID, scope.ProfileID, scope.Generation, op} {
		hash.Write([]byte(value))
		hash.Write([]byte{0})
	}
	hash.Write(body)
	var result [32]byte
	copy(result[:], hash.Sum(nil))
	return result
}

func (h *Host) publishLocked(id, generation string) {
	for _, s := range h.sessions {
		for _, nav := range s.contexts {
			if nav.Scope.ProfileID == id && nav.Scope.Generation == generation {
				nav.Cursor++
			}
		}
	}
}

type Changes struct {
	ReplacementPreview bool   `json:"replacementPreview"`
	Cursor             uint64 `json:"cursor"`
	Changed            bool   `json:"changed"`
	Gap                bool   `json:"gap"`
}

func (h *Host) Changes(ctx context.Context, token, csrf string, scope core.ClientContext, after uint64) (Changes, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	s, err := h.sessionLocked(token, csrf)
	if err != nil {
		return Changes{}, err
	}
	nav := s.contexts[scope.ContextID]
	if nav == nil || nav.Scope != scope {
		return Changes{}, ErrContext
	}
	s.seen[scope.ContextID] = h.now()
	if h.replacing == scope.ProfileID {
		return Changes{}, ErrMaintenance
	}
	generation, err := h.store.Generation(ctx, scope.ProfileID)
	if err != nil {
		return Changes{}, err
	}
	if generation != scope.Generation {
		return Changes{}, core.ErrConflict
	}
	out := Changes{Cursor: nav.Cursor, Changed: after != nav.Cursor, Gap: after > nav.Cursor || nav.Cursor-after > 1}
	now := h.now()
	for _, other := range h.sessions {
		if !now.Before(other.expires) {
			continue
		}
		for _, n := range other.inspected {
			if n.preview.ProfileID == scope.ProfileID && n.generation == generation && now.Before(n.expires) {
				out.ReplacementPreview = true
				return out, nil
			}
		}
	}
	return out, nil
}
