package storage

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"portfolio/internal/core"
)

const projectTimestamp = "2006-01-02T15:04:05.000000000Z"
const projectFields = "id,name,revision,created_at,modified_at,initiated,coalesce(folder_id,'')"

func scanProject(row interface{ Scan(...any) error }) (core.Project, error) {
	var p core.Project
	err := row.Scan(&p.ID, &p.Name, &p.Revision, &p.CreatedAt, &p.ModifiedAt, &p.Initiated, &p.FolderID)
	if errors.Is(err, sql.ErrNoRows) {
		return p, core.ErrProjectMissing
	}
	return p, err
}
func (s *Store) ListProjects(ctx context.Context, owner string) ([]core.Project, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT "+projectFields+" FROM projects WHERE profile_id=? AND deleted=0 AND initiated=0 ORDER BY created_at,id", owner)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	projects := []core.Project{}
	for rows.Next() {
		p, err := scanProject(rows)
		if err != nil {
			return nil, err
		}
		projects = append(projects, p)
	}
	return projects, rows.Err()
}

func (s *Store) initiationContext() string {
	if s.client != nil {
		return s.client.Scope.ContextID
	}
	return ""
}
func (s *Store) PendingProject(ctx context.Context, owner string) (core.Project, error) {
	return scanProject(s.db.QueryRowContext(ctx, "SELECT "+projectFields+" FROM projects WHERE profile_id=? AND deleted=0 AND initiated=1 AND initiation_context=?", owner, s.initiationContext()))
}

const liveProject = " FROM projects WHERE profile_id=? AND id=? AND deleted=0 AND (initiated=0 OR initiation_context=?)"

func (s *Store) ReadProject(ctx context.Context, owner, id string) (core.Project, error) {
	return scanProject(s.db.QueryRowContext(ctx, "SELECT "+projectFields+liveProject, owner, id, s.initiationContext()))
}
func (s *Store) CreateProject(ctx context.Context, owner, name string) (core.Project, error) {
	return s.CreateProjectInFolder(ctx, owner, name, "")
}
func (s *Store) CreateProjectInFolder(ctx context.Context, owner, name, folder string) (core.Project, error) {
	now := time.Now().UTC().Format(projectTimestamp)
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return core.Project{}, err
	}
	defer tx.Rollback()
	if err = checkProjectFolder(ctx, tx, owner, folder); err != nil {
		return core.Project{}, err
	}
	p, err := scanProject(tx.QueryRowContext(ctx, "INSERT INTO projects(id,profile_id,name,revision,created_at,modified_at,initiated,folder_id,initiation_context) VALUES(?,?,?,1,?,?,1,NULLIF(?,''),?) RETURNING "+projectFields, newID(), owner, name, now, now, folder, s.initiationContext()))
	if err != nil {
		return p, err
	}
	if err = initialWorkspace(ctx, tx, p.ID); err != nil {
		return p, err
	}
	return p, tx.Commit()
}
func (s *Store) RenameProject(ctx context.Context, owner, id, name string, revision int64) (core.Project, error) {
	return s.updateProject(ctx, owner, id, name, revision, false)
}
func (s *Store) DeleteProject(ctx context.Context, owner, id, confirmation string, revision int64) error {
	_, err := s.updateProject(ctx, owner, id, confirmation, revision, true)
	return err
}
func (s *Store) updateProject(ctx context.Context, owner, id, value string, revision int64, remove bool) (core.Project, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return core.Project{}, err
	}
	defer tx.Rollback()
	p, err := scanProject(tx.QueryRowContext(ctx, "SELECT "+projectFields+liveProject, owner, id, s.initiationContext()))
	if err != nil {
		return core.Project{}, err
	}
	if p.Revision != revision {
		return core.Project{}, core.ErrConflict
	}
	if remove {
		if p.Name != value {
			return core.Project{}, core.ErrProject
		}
		value = ""
	}
	p, err = scanProject(tx.QueryRowContext(ctx, "UPDATE projects SET name=?,deleted=?,revision=revision+1,modified_at=? WHERE profile_id=? AND id=? RETURNING "+projectFields, value, remove, time.Now().UTC().Format(projectTimestamp), owner, id))
	if err != nil {
		return core.Project{}, err
	}
	return p, tx.Commit()
}
