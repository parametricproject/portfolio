package storage

import (
	"context"
	"database/sql"
	_ "embed"
	"errors"
	"portfolio/internal/core"
	"time"
)

//go:embed project-folders.sql
var projectFolderUpgrade string

const folderFields = "id,coalesce(parent_id,''),name,revision"

func scanFolder(row interface{ Scan(...any) error }) (core.ProjectFolder, error) {
	var f core.ProjectFolder
	err := row.Scan(&f.ID, &f.ParentID, &f.Name, &f.Revision)
	if errors.Is(err, sql.ErrNoRows) {
		err = core.ErrProjectMissing
	}
	return f, err
}
func (s *Store) ListProjectFolders(ctx context.Context, owner string) ([]core.ProjectFolder, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT "+folderFields+" FROM project_folders WHERE profile_id=? AND deleted=0 ORDER BY id", owner)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	folders := []core.ProjectFolder{}
	for rows.Next() {
		f, e := scanFolder(rows)
		if e != nil {
			return nil, e
		}
		folders = append(folders, f)
	}
	return folders, rows.Err()
}
func checkProjectFolder(ctx context.Context, tx *sql.Tx, owner, id string) error {
	if id == "" {
		return nil
	}
	_, err := scanFolder(tx.QueryRowContext(ctx, "SELECT "+folderFields+" FROM project_folders WHERE profile_id=? AND id=? AND deleted=0", owner, id))
	return err
}
func (s *Store) WriteProjectFolder(ctx context.Context, owner string, in core.FolderCommand) (core.ProjectFolder, error) {
	var f core.ProjectFolder
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return f, err
	}
	defer tx.Rollback()
	parent := ""
	if in.ParentID != nil {
		parent = *in.ParentID
	}
	if err = checkProjectFolder(ctx, tx, owner, parent); err != nil {
		return f, err
	}
	if in.Action == "create" {
		f, err = scanFolder(tx.QueryRowContext(ctx, "INSERT INTO project_folders(id,profile_id,parent_id,name) VALUES(?,?,NULLIF(?,''),?) RETURNING "+folderFields, newID(), owner, parent, in.Name))
	} else {
		f, err = scanFolder(tx.QueryRowContext(ctx, "SELECT "+folderFields+" FROM project_folders WHERE profile_id=? AND id=? AND deleted=0", owner, in.ID))
		if err != nil {
			return f, err
		}
		if f.Revision != in.Revision {
			return f, core.ErrConflict
		}
		switch in.Action {
		case "rename":
			if f.Name != in.Name {
				f, err = scanFolder(tx.QueryRowContext(ctx, "UPDATE project_folders SET name=?,revision=revision+1 WHERE id=? RETURNING "+folderFields, in.Name, in.ID))
			}
		case "move":
			if parent != f.ParentID {
				var cycle bool
				err = tx.QueryRowContext(ctx, `WITH RECURSIVE ancestors(id,parent_id) AS (
         SELECT id,parent_id FROM project_folders WHERE id=? UNION
         SELECT p.id,p.parent_id FROM project_folders p JOIN ancestors a ON a.parent_id=p.id)
         SELECT EXISTS(SELECT 1 FROM ancestors WHERE id=?)`, parent, in.ID).Scan(&cycle)
				if err != nil {
					return f, err
				}
				if cycle {
					return f, core.ErrProject
				}
				f, err = scanFolder(tx.QueryRowContext(ctx, "UPDATE project_folders SET parent_id=NULLIF(?,''),revision=revision+1 WHERE id=? RETURNING "+folderFields, parent, in.ID))
			}
		case "delete":
			if in.Confirmation != f.Name {
				return f, core.ErrProject
			}
			var occupied bool
			err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM project_folders WHERE parent_id=? AND deleted=0)
      OR EXISTS(SELECT 1 FROM projects WHERE folder_id=? AND deleted=0)`, f.ID, f.ID).Scan(&occupied)
			if err != nil {
				return f, err
			}
			if occupied {
				return f, core.ErrProject
			}
			f, err = scanFolder(tx.QueryRowContext(ctx, "UPDATE project_folders SET deleted=1,name='',parent_id=NULL,revision=revision+1 WHERE id=? RETURNING "+folderFields, in.ID))
		default:
			return f, core.ErrProject
		}
	}
	if err != nil {
		return f, err
	}
	return f, tx.Commit()
}
func (s *Store) MoveProject(ctx context.Context, owner, id, folder string, rev int64) (core.Project, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return core.Project{}, err
	}
	defer tx.Rollback()
	p, err := scanProject(tx.QueryRowContext(ctx, "SELECT "+projectFields+liveProject, owner, id, s.initiationContext()))
	if err != nil {
		return p, err
	}
	if p.Initiated {
		return p, core.ErrEnvironment
	}
	if p.Revision != rev {
		return p, core.ErrConflict
	}
	if err = checkProjectFolder(ctx, tx, owner, folder); err != nil {
		return p, err
	}
	if p.FolderID != folder {
		p, err = scanProject(tx.QueryRowContext(ctx, "UPDATE projects SET folder_id=NULLIF(?,''),revision=revision+1,modified_at=? WHERE id=? RETURNING "+projectFields, folder, time.Now().UTC().Format(projectTimestamp), id))
		if err != nil {
			return p, err
		}
	}
	return p, tx.Commit()
}
