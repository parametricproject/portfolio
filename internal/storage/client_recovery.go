// SPDX-License-Identifier: Apache-2.0
package storage

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"portfolio/internal/core"
	"time"
)

type clientTicket struct {
	scope            core.ClientContext
	sessionID        string
	item             *stagedProfile
	targetGeneration string
	expires          time.Time
}

func (s *Store) retainsClientStage(name string) bool {
	for _, ticket := range s.clientTickets {
		if ticket.item.generation == name {
			return true
		}
	}
	return false
}
func (s *Store) dropTicket(id string) error {
	t := s.clientTickets[id]
	if t == nil {
		return nil
	}
	if !t.item.rollback {
		root, err := s.recoveryRoot()
		if err != nil {
			return err
		}
		if err = os.RemoveAll(filepath.Join(root, t.item.generation)); err != nil {
			return err
		}
	}
	delete(s.clientTickets, id)
	return nil
}

func (s *Store) PruneRecovery(now time.Time) error {
	for id, t := range s.clientTickets {
		if !now.Before(t.expires) {
			if err := s.dropTicket(id); err != nil {
				return err
			}
		}
	}
	return nil
}

func (s *Store) PreviewForContext(ctx context.Context, scope core.ClientContext, sessionID string, input io.Reader, rollback bool) (*core.RecoveryPreview, error) {
	stage, err := s.PrepareArchive(ctx, scope, input, rollback)
	if err != nil || stage == nil {
		return nil, err
	}
	defer stage.Close()
	return stage.Admit(ctx, scope, sessionID)
}

func (s *Store) ConfirmForContext(ctx context.Context, scope core.ClientContext, sessionID, ticket, name string, rollback bool) (string, error) {
	if err := s.PruneRecovery(time.Now()); err != nil {
		return "", err
	}
	t := s.clientTickets[scope.ContextID]
	if t == nil || t.scope != scope || t.sessionID != sessionID || t.item.Ticket != ticket || t.item.rollback != rollback {
		return "", core.ErrConflict
	}
	actual, err := s.Generation(ctx, t.item.ProfileID)
	if err != nil && !(errors.Is(err, core.ErrOwnership) && !t.item.Installed) {
		return "", err
	}
	if actual != t.targetGeneration {
		return "", core.ErrConflict
	}
	if rollback {
		s.rollback = t.item
	} else {
		s.preview = t.item
	}
	err = s.RestoreProfile(ctx, scope.ProfileID, ticket, name)
	s.preview = nil
	s.rollback = nil
	if err == nil {
		delete(s.clientTickets, scope.ContextID)
	}
	return t.item.ProfileID, err
}

type preparedArchive struct {
	store *Store
	temp  string
	stage *stagedProfile
}

func (a *preparedArchive) Close() {
	if a.temp != "" {
		os.RemoveAll(a.temp)
	}
}

func (s *Store) PrepareArchive(ctx context.Context, scope core.ClientContext, input io.Reader, rollback bool) (core.PreparedArchive, error) {
	if rollback {
		stage := Store{reg: s.reg, root: s.root}
		p, err := stage.RollbackInfo(ctx, scope.ProfileID)
		if err != nil || p == nil {
			return nil, err
		}
		return &preparedArchive{store: s, stage: stage.rollback}, nil
	}
	root, err := s.recoveryRoot()
	if err != nil {
		return nil, err
	}
	private, err := os.MkdirTemp(root, "upload-inspect-")
	if err != nil {
		return nil, err
	}
	a := &preparedArchive{store: s, temp: private}
	isolated := Store{root: filepath.Join(private, "profiles"), reg: s.reg}
	if _, err = isolated.InspectProfile(ctx, scope.ProfileID, input); err != nil {
		a.Close()
		return nil, err
	}
	a.stage = isolated.preview
	return a, nil
}
func (a *preparedArchive) Admit(ctx context.Context, scope core.ClientContext, session string) (*core.RecoveryPreview, error) {
	s := a.store
	if err := s.PruneRecovery(time.Now()); err != nil {
		return nil, err
	}
	if err := s.dropTicket(scope.ContextID); err != nil {
		return nil, err
	}
	if len(s.clientTickets) >= 8 {
		return nil, core.ErrCapacity
	}
	item := a.stage
	installed, err := s.installed(ctx, item.ProfileID)
	if err != nil {
		return nil, err
	}
	if installed != item.Installed {
		return nil, core.ErrConflict
	}
	var generation string
	if installed {
		generation, err = s.Generation(ctx, item.ProfileID)
		if err != nil {
			return nil, err
		}
	}
	root, err := s.recoveryRoot()
	if err != nil {
		return nil, err
	}
	if item.rollback {
		var current string
		if err = s.reg.QueryRowContext(ctx, "SELECT generation FROM rollback_generations WHERE profile_id=?", item.ProfileID).Scan(&current); err != nil || current != item.generation {
			return nil, core.ErrConflict
		}
	} else if err = os.Rename(filepath.Join(a.temp, "recovery", item.generation), filepath.Join(root, item.generation)); err != nil {
		return nil, err
	}
	if s.clientTickets == nil {
		s.clientTickets = make(map[string]*clientTicket)
	}
	s.clientTickets[scope.ContextID] = &clientTicket{scope, session, item, generation, time.Now().Add(5 * time.Minute)}
	return &item.RecoveryPreview, nil
}
