package core

import (
	"context"
	"errors"
	"io"
	"os"
)

var ErrRecoveryRestart = errors.New("restart required to replay profile activation")
var ErrArchive = errors.New("invalid or incompatible backup")
var ErrSpace = errors.New("insufficient recovery staging space")
var ErrCapacity = errors.New("backup capacity or available storage exceeded")

type RecoveryPreview struct {
	Ticket    string `json:"ticket"`
	ProfileID string `json:"profileId"`
	Name      string `json:"name"`
	Installed bool   `json:"installed"`
	Bytes     int64  `json:"bytes"`
	Schema    int    `json:"schema"`
}
type RecoveryStatus struct {
	Outcome string `json:"outcome"`
	At      string `json:"at"`
}
type RecoveryStore interface {
	StageExport(context.Context, string) (*os.File, error)
	RecoveryStatus(context.Context, string) (*RecoveryStatus, error)
	ExportProfile(context.Context, string, io.Writer) error
	InspectProfile(context.Context, string, io.Reader) (RecoveryPreview, error)
	RestoreProfile(context.Context, string, string, string) error
	RollbackInfo(context.Context, string) (*RecoveryPreview, error)
}

func (m *Menu) StageExport(ctx context.Context) (*os.File, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.profiles.StageExport(ctx, m.active)
}
func (m *Menu) ExportProfile(ctx context.Context, w io.Writer) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.profiles.ExportProfile(ctx, m.active, w)
}
func (m *Menu) InspectProfile(ctx context.Context, r io.Reader) (RecoveryPreview, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.profiles.InspectProfile(ctx, m.active, r)
}
func (m *Menu) RollbackInfo(ctx context.Context) (*RecoveryPreview, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.profiles.RollbackInfo(ctx, m.active)
}
func (m *Menu) RestoreProfile(ctx context.Context, ticket, name string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.environment.ProjectID != "" {
		return ErrEnvironment
	}
	return m.profiles.RestoreProfile(ctx, m.active, ticket, name)
}

func (m *Menu) RecoveryStatus(ctx context.Context) (*RecoveryStatus, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.profiles.RecoveryStatus(ctx, m.active)
}

// PreparedArchive holds an isolated validated upload until the host rechecks
// its requesting session. Admit runs inside serialized installation dispatch.
type PreparedArchive interface {
	Admit(context.Context, ClientContext, string) (*RecoveryPreview, error)
	Close()
}
