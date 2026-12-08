package core

import "context"

type ProjectFolder struct {
	ID       string `json:"id"`
	ParentID string `json:"parentId"`
	Name     string `json:"name"`
	Revision int64  `json:"revision"`
}

type FolderCommand struct {
	Action       string  `json:"action"`
	ID           string  `json:"id"`
	ParentID     *string `json:"parentId"`
	Name         string  `json:"name"`
	Revision     int64   `json:"revision"`
	Confirmation string  `json:"confirmation"`
}

func (m *Menu) inSystemMenu(ctx context.Context) error {
	if err := m.recoverInitiation(ctx); err != nil {
		return err
	}
	if m.environment.ProjectID != "" {
		return ErrEnvironment
	}
	return nil
}

func (m *Menu) WriteProjectFolder(ctx context.Context, in FolderCommand) (ProjectFolder, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.inSystemMenu(ctx); err != nil {
		return ProjectFolder{}, err
	}
	if in.ParentID != nil && *in.ParentID != "" && !nativeID.MatchString(*in.ParentID) {
		return ProjectFolder{}, ErrProject
	}
	if in.Action == "create" {
		if in.ID != "" || in.Revision != 0 {
			return ProjectFolder{}, ErrProject
		}
	} else if !nativeID.MatchString(in.ID) || in.Revision < 1 {
		return ProjectFolder{}, ErrProject
	}
	switch in.Action {
	case "rename", "create":
		name, err := profileName(in.Name)
		if err != nil {
			return ProjectFolder{}, ErrProject
		}
		in.Name = name
	case "move":
		if in.ParentID == nil {
			return ProjectFolder{}, ErrProject
		}
	case "delete":
		if in.Confirmation == "" {
			return ProjectFolder{}, ErrProject
		}
	default:
		return ProjectFolder{}, ErrProject
	}
	return m.profiles.WriteProjectFolder(ctx, m.active, in)
}

func (m *Menu) MoveProject(ctx context.Context, id, folder string, revision int64) (Project, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.inSystemMenu(ctx); err != nil {
		return Project{}, err
	}
	if !nativeID.MatchString(id) || (folder != "" && !nativeID.MatchString(folder)) || revision < 1 {
		return Project{}, ErrProject
	}
	return m.profiles.MoveProject(ctx, m.active, id, folder, revision)
}
