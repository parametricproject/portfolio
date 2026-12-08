// Package core owns the active profile and the operations offered by the System Menu.
package core

import (
	"context"
	"errors"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"
)

type Profile struct {
	Generation string `json:"generation,omitempty"`
	ID         string `json:"id"`
	Name       string `json:"name"`
	Revision   int64  `json:"revision"`
}

var (
	ErrInvalid   = errors.New("invalid profile input")
	ErrConflict  = errors.New("profile revision changed")
	ErrOwnership = errors.New("profile ownership mismatch")
)

type Profiles interface {
	Installation
	Directories
	Reminders
	Projects
	Read(context.Context, string) (Profile, error)
	Rename(context.Context, string, string, int64) (Profile, error)
}

type Menu struct {
	availableProfiles []Profile
	environment       Environment
	mu                sync.Mutex
	active            string
	profiles          Profiles
}

func NewMenu(id string, profiles Profiles) *Menu { return &Menu{active: id, profiles: profiles} }
func (m *Menu) owned(p Profile, err error) (Profile, error) {
	if err != nil {
		return Profile{}, err
	}
	if p.ID != m.active {
		return Profile{}, ErrOwnership
	}
	return p, nil
}
func (m *Menu) Profile(ctx context.Context) (Profile, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.owned(m.profiles.Read(ctx, m.active))
}
func (m *Menu) Rename(ctx context.Context, name string, revision int64) (Profile, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if revision < 1 {
		return Profile{}, ErrInvalid
	}
	name, err := profileName(name)
	if err != nil {
		return Profile{}, err
	}
	return m.owned(m.profiles.Rename(ctx, m.active, name, revision))
}
func profileName(name string) (string, error) {
	if !utf8.ValidString(name) || strings.IndexFunc(name, unicode.IsControl) >= 0 {
		return "", ErrInvalid
	}
	name = strings.TrimSpace(name)
	if name == "" || utf8.RuneCountInString(name) > 80 {
		return "", ErrInvalid
	}
	return name, nil
}

type ContextBinding struct {
	ContextID string `json:"contextId"`
	ProfileID string `json:"profileId"`
}

// WorkLocation is a display hint. Opening a target still requires a current
// native selection and the authoritative profile generation and revisions.
type WorkLocation struct {
	ProjectID     string `json:"projectId,omitempty"`
	ProjectName   string `json:"projectName,omitempty"`
	WorkspaceID   string `json:"workspaceId,omitempty"`
	WorkspaceName string `json:"workspaceName,omitempty"`
	FocusID       string `json:"focusId,omitempty"`
	FocusName     string `json:"focusName,omitempty"`
}

type DeviceInfo struct {
	DeviceLabel       string `json:"deviceLabel,omitempty"`
	DeviceDescription string `json:"deviceDescription,omitempty"`
}

type SavedWork struct {
	ContextBinding
	WorkLocation
	Generation string `json:"generation"`
	DeviceInfo
	LastActivity string `json:"lastActivity,omitempty"`
	Available    bool   `json:"available"`
}

type ClientContext struct {
	ContextID  string `json:"contextId"`
	ProfileID  string `json:"profileId"`
	Generation string `json:"generation"`
}

func (m *Menu) ClientContext(ctx context.Context, contextID string) (ClientContext, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	generation, err := m.profiles.Generation(ctx, m.active)
	if err != nil {
		return ClientContext{}, err
	}
	return ClientContext{ContextID: contextID, ProfileID: m.active, Generation: generation}, nil
}

// ClientNavigation is held by the host for one authenticated context.
// A context retains the last Workspace and its camera without writing content.
type workspaceCamera struct {
	project, workspace string
	viewport           Viewport
}

type ClientNavigation struct {
	cameras     []workspaceCamera
	Cursor      uint64
	Scope       ClientContext
	Environment Environment
	WorkspaceID string
	Viewport    Viewport
}

// Limit retained presentation state for an authenticated tab. Most recent
// comes first, which also identifies the last selection in each Project.
func (n *ClientNavigation) LastWorkspace(project string) string {
	for _, c := range n.cameras {
		if c.project == project {
			return c.workspace
		}
	}
	return ""
}
func (n *ClientNavigation) SavedCamera(project, workspace string) (Viewport, bool) {
	for _, c := range n.cameras {
		if c.project == project && c.workspace == workspace {
			return c.viewport, true
		}
	}
	return Viewport{}, false
}
func (n *ClientNavigation) RememberCamera(project, workspace string, v Viewport) {
	if len(n.cameras) > 0 && n.cameras[0].project == project && n.cameras[0].workspace == workspace {
		n.cameras[0].viewport = v
		return
	}
	for i, c := range n.cameras {
		if c.project == project && c.workspace == workspace {
			copy(n.cameras[1:i+1], n.cameras[:i])
			n.cameras[0] = workspaceCamera{project, workspace, v}
			return
		}
	}
	if len(n.cameras) < 128 {
		n.cameras = append(n.cameras, workspaceCamera{})
	}
	copy(n.cameras[1:], n.cameras)
	n.cameras[0] = workspaceCamera{project, workspace, v}
}

func NewClientMenu(nav *ClientNavigation, profiles Profiles) *Menu {
	return &Menu{environment: nav.Environment, active: nav.Scope.ProfileID, profiles: profiles}
}
func (m *Menu) Environment() Environment { m.mu.Lock(); defer m.mu.Unlock(); return m.environment }
