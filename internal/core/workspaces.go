package core

import (
	"context"
	"errors"
)

type Workspace struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}
type WorkspaceSet struct {
	Viewport Viewport    `json:"viewport"`
	Revision int64       `json:"revision"`
	Selected string      `json:"selected"`
	Entries  []Workspace `json:"entries"`
}
type WorkspaceChange struct {
	ProjectID           string `json:"projectId"`
	EnvironmentRevision *int64 `json:"environmentRevision"`
	Revision            int64  `json:"revision"`
	Action              string `json:"action"`
	ID                  string `json:"id"`
	Name                string `json:"name"`
	Confirmation        string `json:"confirmation"`
	Step                int    `json:"step"`
}

var ErrWorkspace = errors.New("invalid workspace operation")
var ErrLastWorkspace = errors.New("project requires one workspace")

func (m *Menu) ChangeWorkspace(ctx context.Context, in WorkspaceChange) (WorkspaceSet, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if in.ProjectID == "" || in.EnvironmentRevision == nil || in.Revision < 1 {
		return WorkspaceSet{}, ErrWorkspace
	}
	if m.environment.ProjectID != in.ProjectID || m.environment.Revision != *in.EnvironmentRevision {
		return WorkspaceSet{}, ErrEnvironment
	}
	if (in.Action == "create") != (in.ID == "") {
		return WorkspaceSet{}, ErrWorkspace
	}
	switch in.Action {
	case "create", "rename":
		name, err := profileName(in.Name)
		if err != nil {
			return WorkspaceSet{}, ErrWorkspace
		}
		in.Name = name
	case "move":
		if in.Step != -1 && in.Step != 1 {
			return WorkspaceSet{}, ErrWorkspace
		}
	case "delete":
		if in.Confirmation == "" {
			return WorkspaceSet{}, ErrWorkspace
		}
	case "select":
	default:
		return WorkspaceSet{}, ErrWorkspace
	}
	return m.profiles.ChangeWorkspace(ctx, m.active, in)
}

type Viewport struct {
	X        int64   `json:"x"`
	Y        int64   `json:"y"`
	Zoom     float64 `json:"zoom"`
	Height   int     `json:"height"`
	Revision int64   `json:"revision"`
}

type ViewportChange struct {
	ProjectID           string `json:"projectId"`
	WorkspaceID         string `json:"workspaceId"`
	EnvironmentRevision int64  `json:"environmentRevision"`
	WorkspaceRevision   int64  `json:"workspaceRevision"`
	Viewport
}

const WorkspaceHeight = 1080

// Integer logical units keep transforms exact well beyond a browser's native scroll range.
const MaxViewportX int64 = 1 << 40

func (m *Menu) SaveViewport(ctx context.Context, in ViewportChange) (Viewport, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if in.ProjectID == "" || in.WorkspaceID == "" || in.Revision < 1 || in.WorkspaceRevision < 1 || !in.Viewport.fitsWorkspace() {
		return Viewport{}, ErrWorkspace
	}
	if m.environment.ProjectID != in.ProjectID || m.environment.Revision != in.EnvironmentRevision {
		return Viewport{}, ErrEnvironment
	}
	return m.profiles.SaveViewport(ctx, m.active, in)
}

// The complete visible rectangle must lie within the logical canvas.
func (v Viewport) fitsWorkspace() bool {
	if v.Height < 1 || v.X < 0 || v.X > MaxViewportX || v.Y < 0 || v.Y >= WorkspaceHeight {
		return false
	}
	minimum := float64(v.Height) / WorkspaceHeight
	if !(v.Zoom >= minimum && v.Zoom <= 4*minimum) {
		return false
	}
	return float64(v.Y) <= max(0, WorkspaceHeight-float64(v.Height)/v.Zoom)
}
