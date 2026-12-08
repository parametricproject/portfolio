package storage

import (
	"context"
	"database/sql"
	_ "embed"
	"errors"
	"slices"
	"time"

	"portfolio/internal/core"
)

//go:embed workspaces.sql
var workspaceUpgrade string

func initialWorkspace(ctx context.Context, tx *sql.Tx, project string) error {
	id := newID()
	now := time.Now().UTC().Format(projectTimestamp)
	if _, err := tx.ExecContext(ctx, "INSERT INTO workspaces(id,project_id,name,position,created_at,modified_at) VALUES(?,?,'Workspace 1',0,?,?)", id, project, now, now); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, "UPDATE projects SET selected_workspace=? WHERE id=?", id, project)
	return err
}

func migrateWorkspaces(ctx context.Context, tx *sql.Tx) error {
	if _, err := tx.ExecContext(ctx, workspaceUpgrade); err != nil {
		return err
	}
	rows, err := tx.QueryContext(ctx, "SELECT id FROM projects WHERE deleted=0")
	if err != nil {
		return err
	}
	defer rows.Close()
	var projects []string
	for rows.Next() {
		var id string
		if err = rows.Scan(&id); err != nil {
			return err
		}
		projects = append(projects, id)
	}
	if err = rows.Err(); err != nil {
		return err
	}
	for _, id := range projects {
		if err = initialWorkspace(ctx, tx, id); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) workspaceSet(ctx context.Context, tx *sql.Tx, owner, project string) (core.WorkspaceSet, error) {
	var set core.WorkspaceSet
	selected, last := "", ""
	if s.client != nil {
		selected = s.client.WorkspaceID
		last = s.client.LastWorkspace(project)
	}
	err := tx.QueryRowContext(ctx, `SELECT p.workspace_revision,w.id,w.viewport_x,w.viewport_y,coalesce(w.viewport_scale,w.viewport_zoom),w.viewport_height,w.viewport_revision
 FROM projects p JOIN workspaces w ON w.id=coalesce((SELECT id FROM workspaces WHERE id=? AND project_id=p.id AND deleted=0),(SELECT id FROM workspaces WHERE id=? AND project_id=p.id AND deleted=0),p.selected_workspace) AND w.project_id=p.id
 WHERE p.profile_id=? AND p.id=? AND p.deleted=0 AND w.deleted=0 AND (p.initiated=0 OR p.initiation_context=?)`, selected, last, owner, project, s.initiationContext()).Scan(&set.Revision, &set.Selected, &set.Viewport.X, &set.Viewport.Y, &set.Viewport.Zoom, &set.Viewport.Height, &set.Viewport.Revision)
	if errors.Is(err, sql.ErrNoRows) {
		return set, core.ErrProjectMissing
	}
	if err != nil {
		return set, err
	}
	rows, err := tx.QueryContext(ctx, "SELECT id,name FROM workspaces WHERE project_id=? AND deleted=0 ORDER BY position,id", project)
	if err != nil {
		return set, err
	}
	defer rows.Close()
	for rows.Next() {
		var w core.Workspace
		if err = rows.Scan(&w.ID, &w.Name); err != nil {
			return set, err
		}
		set.Entries = append(set.Entries, w)
	}
	if err = rows.Err(); err != nil {
		return set, err
	}
	if s.client != nil {
		if s.client.WorkspaceID == set.Selected && s.client.Viewport.Revision > 0 {
			set.Viewport = s.client.Viewport
		} else if v, ok := s.client.SavedCamera(project, set.Selected); ok {
			set.Viewport = v
		}
	}
	return set, nil
}

func (s *Store) Workspaces(ctx context.Context, owner, project string) (core.WorkspaceSet, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return core.WorkspaceSet{}, err
	}
	defer tx.Rollback()
	set, err := s.workspaceSet(ctx, tx, owner, project)
	if err == nil && s.client != nil {
		s.client.WorkspaceID = set.Selected
		s.client.Viewport = set.Viewport
		s.client.RememberCamera(project, set.Selected, set.Viewport)
	}
	return set, err
}

func (s *Store) ChangeWorkspace(ctx context.Context, owner string, in core.WorkspaceChange) (core.WorkspaceSet, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return core.WorkspaceSet{}, err
	}
	defer tx.Rollback()
	set, err := s.workspaceSet(ctx, tx, owner, in.ProjectID)
	if err != nil {
		return set, err
	}
	if set.Revision != in.Revision {
		return set, core.ErrConflict
	}
	var pending bool
	if err = tx.QueryRowContext(ctx, "SELECT initiated FROM projects WHERE id=?", in.ProjectID).Scan(&pending); err != nil {
		return set, err
	}
	if pending && in.Action != "rename" && in.Action != "select" {
		return set, core.ErrWorkspace
	}
	index := slices.IndexFunc(set.Entries, func(w core.Workspace) bool { return w.ID == in.ID })
	if in.Action != "create" && index < 0 {
		return set, core.ErrWorkspace
	}
	now := time.Now().UTC().Format(projectTimestamp)
	switch in.Action {
	case "create":
		set.Selected = newID()
		_, err = tx.ExecContext(ctx, `INSERT INTO workspaces(id,project_id,name,position,created_at,modified_at)
   SELECT ?,?,?,coalesce(max(position),-1)+1,?,? FROM workspaces WHERE project_id=? AND deleted=0`, set.Selected, in.ProjectID, in.Name, now, now, in.ProjectID)
	case "select":
		if s.client != nil {
			if set.Selected == in.ID {
				return set, nil
			}
			prev := *s.client
			s.client.WorkspaceID = in.ID
			s.client.Viewport = core.Viewport{}
			set, err = s.workspaceSet(ctx, tx, owner, in.ProjectID)
			if err != nil {
				*s.client = prev
				return set, err
			}
			s.client.Viewport = set.Viewport
			s.client.RememberCamera(in.ProjectID, set.Selected, set.Viewport)
			return set, nil
		}
		set.Selected = in.ID
	case "rename":
		_, err = tx.ExecContext(ctx, "UPDATE workspaces SET name=?,modified_at=?,revision=revision+1 WHERE id=?", in.Name, now, in.ID)
	case "move":
		next := index + in.Step
		if next < 0 || next >= len(set.Entries) {
			return set, core.ErrWorkspace
		}
		peer := set.Entries[next].ID
		var first, second int64
		err = tx.QueryRowContext(ctx, "SELECT a.position,b.position FROM workspaces a,workspaces b WHERE a.id=? AND b.id=?", in.ID, peer).Scan(&first, &second)
		if err == nil {
			_, err = tx.ExecContext(ctx, "UPDATE workspaces SET position=CASE id WHEN ? THEN ? ELSE ? END,modified_at=?,revision=revision+1 WHERE id IN (?,?)", in.ID, second, first, now, in.ID, peer)
		}
	case "delete":
		if in.Confirmation != set.Entries[index].Name {
			return set, core.ErrWorkspace
		}
		if len(set.Entries) == 1 {
			return set, core.ErrLastWorkspace
		}
		if set.Selected == in.ID {
			next := index + 1
			if next == len(set.Entries) {
				next = index - 1
			}
			set.Selected = set.Entries[next].ID
		}
		_, err = tx.ExecContext(ctx, "UPDATE workspaces SET deleted=1,name='',position=0,modified_at=?,revision=revision+1 WHERE id=?", now, in.ID)
	default:
		return set, core.ErrWorkspace
	}
	if err != nil {
		return set, err
	}
	update := "UPDATE projects SET workspace_revision=workspace_revision+1,selected_workspace=? WHERE id=?"
	if s.client != nil {
		update = "UPDATE projects SET workspace_revision=workspace_revision+1,selected_workspace=CASE WHEN EXISTS(SELECT 1 FROM workspaces w WHERE w.id=projects.selected_workspace AND w.deleted=0) THEN selected_workspace ELSE ? END WHERE id=?"
	}
	if _, err = tx.ExecContext(ctx, update, set.Selected, in.ProjectID); err != nil {
		return set, err
	}
	if s.client != nil {
		next := set.Selected
		if err = tx.Commit(); err != nil {
			return set, err
		}
		if s.client.WorkspaceID != next {
			s.client.WorkspaceID = next
			s.client.Viewport = core.Viewport{}
		}
		return s.Workspaces(ctx, owner, in.ProjectID)
	}
	set, err = s.workspaceSet(ctx, tx, owner, in.ProjectID)
	if err != nil {
		return set, err
	}
	return set, tx.Commit()
}

func (s *Store) SaveViewport(ctx context.Context, owner string, in core.ViewportChange) (core.Viewport, error) {
	if s.client != nil {
		set, err := s.Workspaces(ctx, owner, in.ProjectID)
		if err != nil {
			return core.Viewport{}, err
		}
		if set.Selected != in.WorkspaceID || in.WorkspaceRevision != set.Revision || in.Revision != set.Viewport.Revision {
			return core.Viewport{}, core.ErrConflict
		}
		in.Viewport.Revision++
		s.client.Viewport = in.Viewport
		s.client.RememberCamera(in.ProjectID, in.WorkspaceID, in.Viewport)
		return in.Viewport, nil
	}
	var saved core.Viewport
	err := s.db.QueryRowContext(ctx, `UPDATE workspaces SET viewport_x=?,viewport_y=?,viewport_scale=?,viewport_height=?, viewport_revision=viewport_revision+1
 WHERE id=? AND project_id=? AND deleted=0 AND viewport_revision=?
 AND EXISTS (SELECT 1 FROM projects WHERE id=workspaces.project_id AND profile_id=? AND deleted=0
 AND selected_workspace=workspaces.id AND workspace_revision=?)
 RETURNING viewport_x,viewport_y,viewport_scale,viewport_height,viewport_revision`, in.X, in.Y, in.Zoom, in.Height, in.WorkspaceID, in.ProjectID, in.Revision, owner, in.WorkspaceRevision).Scan(&saved.X, &saved.Y, &saved.Zoom, &saved.Height, &saved.Revision)
	if errors.Is(err, sql.ErrNoRows) {
		return saved, core.ErrConflict
	}
	return saved, err
}
