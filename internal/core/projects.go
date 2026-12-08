package core

import (
	"context"
	"errors"
)

type Project struct {
	FolderID   string `json:"folderId"`
	Initiated  bool   `json:"initiated,omitempty"`
	ID         string `json:"id"`
	Name       string `json:"name"`
	Revision   int64  `json:"revision"`
	CreatedAt  string `json:"createdAt"`
	ModifiedAt string `json:"modifiedAt"`
}

type Environment struct {
	ProjectID string `json:"projectId"`
	Revision  int64  `json:"revision"`
}

type ProjectSnapshot struct {
	Folders       []ProjectFolder `json:"folders"`
	ActiveProject *Project        `json:"activeProject,omitempty"`
	Workspaces    *WorkspaceSet   `json:"workspaces,omitempty"`
	Projects      []Project       `json:"projects"`
	Environment   Environment     `json:"environment"`
}

type Projects interface {
	FocusStore
	SaveViewport(context.Context, string, ViewportChange) (Viewport, error)
	Workspaces(context.Context, string, string) (WorkspaceSet, error)
	ChangeWorkspace(context.Context, string, WorkspaceChange) (WorkspaceSet, error)
	PendingProject(context.Context, string) (Project, error)
	ListProjects(context.Context, string) ([]Project, error)
	ReadProject(context.Context, string, string) (Project, error)
	CreateProjectInFolder(context.Context, string, string, string) (Project, error)
	ListProjectFolders(context.Context, string) ([]ProjectFolder, error)
	WriteProjectFolder(context.Context, string, FolderCommand) (ProjectFolder, error)
	MoveProject(context.Context, string, string, string, int64) (Project, error)
	RenameProject(context.Context, string, string, string, int64) (Project, error)
	DeleteProject(context.Context, string, string, string, int64) error
}

var (
	ErrProject        = errors.New("invalid project command")
	ErrProjectMissing = errors.New("project not found")
	ErrEnvironment    = errors.New("environment conflict")
)

func (m *Menu) Projects(ctx context.Context) (ProjectSnapshot, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.recoverInitiation(ctx); err != nil {
		return ProjectSnapshot{}, err
	}
	projects, err := m.profiles.ListProjects(ctx, m.active)
	snapshot := ProjectSnapshot{Projects: projects, Environment: m.environment}
	if err == nil {
		snapshot.Folders, err = m.profiles.ListProjectFolders(ctx, m.active)
	}
	if err == nil && m.environment.ProjectID != "" {
		p, e := m.profiles.ReadProject(ctx, m.active, m.environment.ProjectID)
		if e != nil {
			return snapshot, e
		}
		snapshot.ActiveProject = &p
		var set WorkspaceSet
		set, err = m.profiles.Workspaces(ctx, m.active, m.environment.ProjectID)
		snapshot.Workspaces = &set
	}
	return snapshot, err
}

// The unfinished initiation is durable but absent from discovery. Reattach it
// after restart or session invalidation before serving a new environment.
func (m *Menu) recoverInitiation(ctx context.Context) error {
	if m.environment.ProjectID != "" {
		return nil
	}
	p, err := m.profiles.PendingProject(ctx, m.active)
	if errors.Is(err, ErrProjectMissing) {
		return nil
	}
	if err == nil {
		m.environment = Environment{ProjectID: p.ID, Revision: m.environment.Revision + 1}
	}
	return err
}

func (m *Menu) CreateProject(ctx context.Context, name string) (Project, error) {
	return m.CreateProjectInFolder(ctx, name, "")
}
func (m *Menu) CreateProjectInFolder(ctx context.Context, name, folder string) (Project, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.environment.ProjectID != "" {
		return Project{}, ErrEnvironment
	}
	name, err := profileName(name)
	if err != nil {
		return Project{}, ErrProject
	}
	if err = m.recoverInitiation(ctx); err != nil {
		return Project{}, err
	}
	if m.environment.ProjectID != "" {
		return Project{}, ErrEnvironment
	}
	p, err := m.profiles.CreateProjectInFolder(ctx, m.active, name, folder)
	if err == nil {
		m.environment = Environment{ProjectID: p.ID, Revision: m.environment.Revision + 1}
	}
	return p, err
}
func (m *Menu) RenameProject(ctx context.Context, id, name string, revision int64) (Project, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.recoverInitiation(ctx); err != nil {
		return Project{}, err
	}
	if m.environment.ProjectID != "" {
		return Project{}, ErrEnvironment
	}
	name, err := profileName(name)
	if err != nil || id == "" || revision < 1 {
		return Project{}, ErrProject
	}
	return m.profiles.RenameProject(ctx, m.active, id, name, revision)
}
func (m *Menu) DeleteProject(ctx context.Context, id, confirmation string, revision int64) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.recoverInitiation(ctx); err != nil {
		return err
	}
	if m.environment.ProjectID != "" {
		return ErrEnvironment
	}
	if id == "" || confirmation == "" || revision < 1 {
		return ErrProject
	}
	return m.profiles.DeleteProject(ctx, m.active, id, confirmation, revision)
}
func (m *Menu) LaunchProject(ctx context.Context, id string, revision, environmentRevision int64) (Environment, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if id == "" || revision < 1 || environmentRevision < 0 {
		return Environment{}, ErrProject
	}
	if err := m.recoverInitiation(ctx); err != nil {
		return Environment{}, err
	}
	if m.environment.Revision != environmentRevision {
		return Environment{}, ErrConflict
	}
	if m.environment.ProjectID != "" {
		return Environment{}, ErrEnvironment
	}
	p, err := m.profiles.ReadProject(ctx, m.active, id)
	if err != nil {
		return Environment{}, err
	}
	if p.ID != id {
		return Environment{}, ErrOwnership
	}
	if p.Revision != revision {
		return Environment{}, ErrConflict
	}
	m.environment = Environment{ProjectID: p.ID, Revision: environmentRevision + 1}
	return m.environment, nil
}
func (m *Menu) ReturnFromProject(ctx context.Context, id string, environmentRevision int64, discard bool) (Environment, error) {
	return m.ReturnToMenu(ctx, id, environmentRevision, discard, "")
}

// An alert can disappear while the consumer resolves a draft. Recheck its
// profile identity under the environment lock before closing the Project.
func (m *Menu) ReturnToMenu(ctx context.Context, id string, environmentRevision int64, discard bool, reminderID string) (Environment, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if id == "" || environmentRevision < 0 {
		return Environment{}, ErrProject
	}
	if err := m.recoverInitiation(ctx); err != nil {
		return Environment{}, err
	}
	if m.environment.Revision != environmentRevision {
		return Environment{}, ErrConflict
	}
	if m.environment.ProjectID != id {
		return Environment{}, ErrEnvironment
	}
	p, err := m.profiles.ReadProject(ctx, m.active, id)
	if err != nil {
		return Environment{}, err
	}
	if reminderID != "" {
		rows, err := m.profiles.Alerts(ctx, m.active)
		if err != nil {
			return Environment{}, err
		}
		found := false
		for _, row := range rows {
			if row.Source == "profile" && row.ID == reminderID {
				found = true
				break
			}
		}
		if !found {
			return Environment{}, ErrConflict
		}
	}
	if p.Initiated != discard {
		return Environment{}, ErrConflict
	}
	if discard {
		if err = m.profiles.DeleteProject(ctx, m.active, id, p.Name, p.Revision); err != nil {
			return Environment{}, err
		}
	}
	m.environment = Environment{Revision: environmentRevision + 1}
	return m.environment, nil
}

// EndSession releases transient environment state; records and the profile's
// background services live independently of browser authorization.
func (m *Menu) EndSession() {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.environment.ProjectID != "" {
		m.environment = Environment{Revision: m.environment.Revision + 1}
	}
}
