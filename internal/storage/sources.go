package storage

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"

	"portfolio/internal/core"
)

const sourceQuery = `SELECT id,kind,name,revision,ifnull(parent_id,''),ifnull(schema_id,''),alias,value_type,value,size,sha256,source_key,
 CASE kind WHEN 'entity' THEN (SELECT d.source_key FROM native_sources d WHERE d.id=n.parent_id)||'.'||source_key ELSE source_key END,
 (SELECT json_group_array(label ORDER BY position) FROM entity_aliases a WHERE a.entity_id=n.id)
 FROM native_sources n WHERE deleted=0`

type sourceReader interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

func scanSource(row interface{ Scan(...any) error }) (core.NativeSource, error) {
	var s core.NativeSource
	var aliases string
	err := row.Scan(&s.ID, &s.Kind, &s.Name, &s.Revision, &s.ParentID, &s.SchemaID, &s.Alias, &s.ValueType, &s.Value, &s.Size, &s.Hash, &s.Key, &s.QualifiedID, &aliases)
	if err == nil {
		err = json.Unmarshal([]byte(aliases), &s.Aliases)
	}
	if errors.Is(err, sql.ErrNoRows) {
		err = core.ErrSourceMissing
	}
	if s.Kind == "entity" {
		s.Domain = s.ParentID
	}
	return s, err
}
func source(ctx context.Context, db sourceReader, id string) (core.NativeSource, error) {
	return scanSource(db.QueryRowContext(ctx, sourceQuery+" AND id=?", id))
}
func verifyOwner(ctx context.Context, db sourceReader, owner string) error {
	var id string
	if err := db.QueryRowContext(ctx, "SELECT id FROM profile WHERE singleton=1").Scan(&id); err != nil {
		return err
	}
	if id != owner || !uuid7.MatchString(owner) {
		return core.ErrOwnership
	}
	return nil
}
func (s *Store) Sources(ctx context.Context, owner string) ([]core.NativeSource, error) {
	if err := verifyOwner(ctx, s.db, owner); err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, sourceQuery+" ORDER BY kind,name COLLATE NOCASE,id")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []core.NativeSource{}
	for rows.Next() {
		item, err := scanSource(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

func (s *Store) ResolveSources(ctx context.Context, owner string, ids []string) ([]core.SourceResolution, error) {
	if err := verifyOwner(ctx, s.db, owner); err != nil {
		return nil, err
	}
	out := make([]core.SourceResolution, 0, len(ids))
	for _, id := range ids {
		item, err := source(ctx, s.db, id)
		r := core.SourceResolution{ID: id, Status: "missing"}
		if err != nil && !errors.Is(err, core.ErrSourceMissing) {
			return nil, err
		}
		if err == nil {
			r.Source = &item
			r.Status = "available"
			if item.Kind == "file" {
				dir, e := managedDir(s.root, owner, false)
				if e == nil {
					f, err := verifiedObject(dir, item)
					e = err
					if f != nil {
						f.Close()
					}
					dir.Close()
				}
				if e != nil {
					r.Status = "unavailable"
				}
			}
		}
		out = append(out, r)
	}
	return out, nil
}
func nullable(s string) any {
	if s == "" {
		return nil
	}
	return s
}
func nameAvailable(ctx context.Context, tx *sql.Tx, item core.NativeSource) error {
	// A schema name is reserved throughout its domain, including after a
	// rename. A custom attribute cannot shadow a reusable field.
	if item.Kind == "domain" || item.Kind == "entity" {
		return nil
	}
	var reserved bool
	switch {
	case item.Kind == "schema":
		err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM native_sources a JOIN native_sources e ON e.id=a.parent_id WHERE a.deleted=0 AND a.kind='attribute' AND e.parent_id=? AND a.name=? COLLATE NOCASE AND ifnull(a.schema_id,'')<>?)`, item.ParentID, item.Name, item.ID).Scan(&reserved)
		if err != nil {
			return err
		}
	case item.Kind == "attribute" && item.SchemaID == "":
		err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM native_sources s JOIN native_sources e ON e.parent_id=s.parent_id WHERE e.id=? AND s.deleted=0 AND s.kind='schema' AND s.name=? COLLATE NOCASE)`, item.ParentID, item.Name).Scan(&reserved)
		if err != nil {
			return err
		}
	}
	if reserved {
		return core.ErrInvalid
	}
	var collision bool
	err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM native_sources WHERE deleted=0 AND (kind=? OR (? IN ('file','folder') AND kind IN ('file','folder'))) AND id<>? AND ifnull(parent_id,'')=?
 AND (name=? COLLATE NOCASE OR (alias<>'' AND alias=? COLLATE NOCASE) OR (?<>'' AND (name=? COLLATE NOCASE OR alias=? COLLATE NOCASE))))`,
		item.Kind, item.Kind, item.ID, item.ParentID, item.Name, item.Name, item.Alias, item.Alias, item.Alias).Scan(&collision)
	if err == nil && collision {
		return core.ErrInvalid
	}
	return err
}
func insertSource(ctx context.Context, tx *sql.Tx, id string, in core.SourceCommand) error {
	item := core.NativeSource{ID: id, Kind: in.Action, Name: in.Name}
	switch in.Action {
	case "entity":
		item.ParentID = in.Domain
		if in.Alias != nil {
			item.Alias = *in.Alias
		}
	case "schema":
		item.ParentID = in.ParentID
		item.ValueType = in.ValueType
	case "attribute":
		item.ParentID = in.ParentID
		item.SchemaID = in.SchemaID
		item.ValueType = in.ValueType
		if in.Value == nil {
			return core.ErrInvalid
		}
		item.Value = *in.Value
	case "folder":
		item.ParentID = in.ParentID
	case "import":
		item.ParentID = in.ParentID
		item.Kind = "file"
		item.Size = int64(len(in.Data))
		item.Hash = fmt.Sprintf("%x", sha256.Sum256(in.Data))
	}
	if (item.Kind == "file" || item.Kind == "folder") && item.ParentID != "" {
		parent, err := source(ctx, tx, item.ParentID)
		if err != nil {
			return err
		}
		if parent.Kind != "folder" {
			return core.ErrInvalid
		}
	}
	if item.Kind == "entity" || item.Kind == "schema" || item.Kind == "attribute" {
		parent, err := source(ctx, tx, item.ParentID)
		if err != nil {
			return err
		}
		if item.Kind == "attribute" {
			if parent.Kind != "entity" {
				return core.ErrInvalid
			}
			if item.SchemaID != "" {
				schema, e := source(ctx, tx, item.SchemaID)
				if e != nil {
					return e
				}
				if schema.Kind != "schema" || schema.ParentID != parent.Domain {
					return core.ErrInvalid
				}
				item.Name = schema.Name
				item.ValueType = schema.ValueType
			}
			if item.ValueType == "" {
				item.ValueType = "text"
			}
			if !core.ValidSourceValue(item.ValueType, item.Value) {
				return core.ErrInvalid
			}
		} else if parent.Kind != "domain" {
			return core.ErrInvalid
		}
	}
	if err := nameAvailable(ctx, tx, item); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, `INSERT INTO native_sources(id,kind,name,parent_id,schema_id,alias,value_type,value,size,sha256) VALUES(?,?,?,?,?,?,?,?,?,?)`, item.ID, item.Kind, item.Name, nullable(item.ParentID), nullable(item.SchemaID), item.Alias, item.ValueType, item.Value, item.Size, item.Hash)
	if err == nil && item.Kind == "file" {
		_, err = tx.ExecContext(ctx, "INSERT INTO source_file_jobs VALUES(?,'import',?)", item.ID, in.Data)
	}
	return err
}
func updateSource(ctx context.Context, tx *sql.Tx, in core.SourceCommand) error {
	item, err := source(ctx, tx, in.ID)
	if err != nil {
		return err
	}
	if item.Revision != in.Revision {
		return core.ErrConflict
	}
	if in.Action == "move" {
		if item.Kind != "file" && item.Kind != "folder" {
			return core.ErrInvalid
		}
		if in.ParentID != "" {
			parent, err := source(ctx, tx, in.ParentID)
			if err != nil {
				return err
			}
			if parent.Kind != "folder" {
				return core.ErrInvalid
			}
			if item.Kind == "folder" {
				var cycle bool
				err = tx.QueryRowContext(ctx, `WITH RECURSIVE chain(id,parent_id) AS (SELECT id,parent_id FROM native_sources WHERE id=? UNION SELECT s.id,s.parent_id FROM native_sources s JOIN chain c ON s.id=c.parent_id) SELECT EXISTS(SELECT 1 FROM chain WHERE id=?)`, in.ParentID, item.ID).Scan(&cycle)
				if err != nil {
					return err
				}
				if cycle {
					return core.ErrInvalid
				}
			}
		}
		if in.ParentID == item.ParentID {
			return nil
		}
		item.ParentID = in.ParentID
		if err = nameAvailable(ctx, tx, item); err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, "UPDATE native_sources SET parent_id=?,revision=revision+1 WHERE id=?", nullable(item.ParentID), item.ID)
		return err
	}
	if in.Action == "delete" {
		var blocked bool
		err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM native_sources WHERE deleted=0 AND (schema_id=? OR (parent_id=? AND ?<>'entity')))
 OR EXISTS(SELECT 1 FROM context_links WHERE target_id=? AND ? IN ('file','folder')) OR EXISTS(SELECT 1 FROM element_references WHERE source_id=? AND ?='file')`, item.ID, item.ID, item.Kind, item.ID, item.Kind, item.ID, item.Kind).Scan(&blocked)
		if err != nil {
			return err
		}
		if blocked {
			return core.ErrSourceUsed
		}
		_, err = tx.ExecContext(ctx, "UPDATE native_sources SET deleted=1,revision=revision+1,name='',source_key='',alias='',value='',value_type='',parent_id=NULL,schema_id=NULL,size=0,sha256='' WHERE deleted=0 AND (id=? OR (parent_id=? AND ?='entity'))", item.ID, item.ID, item.Kind)
		if err == nil && item.Kind == "file" {
			_, err = tx.ExecContext(ctx, "INSERT INTO source_file_jobs VALUES(?,'delete',NULL) ON CONFLICT(id) DO UPDATE SET operation='delete',data=NULL", item.ID)
		}
		return err
	}
	if (item.Kind == "folder" || item.Kind == "file") && !core.ValidFileName(in.Name) {
		return core.ErrInvalid
	}
	if in.Value != nil {
		if item.Kind != "attribute" {
			return core.ErrInvalid
		}
		item.Value = *in.Value
	}
	if item.Kind == "attribute" && (!core.ValidSourceValue(item.ValueType, item.Value) || item.SchemaID != "" && in.Name != item.Name) {
		return core.ErrInvalid
	}
	item.Name = in.Name
	if in.Alias != nil {
		if item.Kind != "entity" {
			return core.ErrInvalid
		}
		item.Alias = *in.Alias
	}
	if err = nameAvailable(ctx, tx, item); err != nil {
		return err
	}
	if item.Kind == "schema" {
		if _, err = tx.ExecContext(ctx, "UPDATE native_sources SET name=?,revision=revision+1 WHERE deleted=0 AND schema_id=? AND name<>?", item.Name, item.ID, item.Name); err != nil {
			return err
		}
	}
	_, err = tx.ExecContext(ctx, "UPDATE native_sources SET name=?,alias=?,value=?,revision=revision+1 WHERE id=?", item.Name, item.Alias, item.Value, item.ID)
	return err
}
func (s *Store) ChangeSource(ctx context.Context, owner string, in core.SourceCommand) ([]core.NativeSource, error) {
	if err := verifyOwner(ctx, s.db, owner); err != nil {
		return nil, err
	}
	if err := recoverMedia(ctx, s.db, s.root, owner); err != nil {
		return nil, err
	}
	id := in.ID
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	if in.Action == "delete" || in.Action == "update" || in.Action == "move" {
		err = updateSource(ctx, tx, in)
	} else {
		id = newID()
		err = insertSource(ctx, tx, id, in)
	}
	if err != nil {
		return nil, err
	}
	if err = writeDiscovery(ctx, tx, id, in); err != nil {
		return nil, err
	}
	if err = tx.Commit(); err != nil {
		return nil, err
	}
	if err = finishFile(ctx, s.db, s.root, owner, id); err != nil {
		return nil, err
	}
	return s.Sources(ctx, owner)
}

func writeDiscovery(ctx context.Context, tx *sql.Tx, id string, in core.SourceCommand) error {
	if in.Action == "delete" {
		_, err := tx.ExecContext(ctx, "DELETE FROM entity_aliases WHERE entity_id=?", id)
		return err
	}
	if in.Action != "domain" && in.Action != "entity" && in.Action != "update" {
		return nil
	}
	item, err := source(ctx, tx, id)
	if err != nil {
		return err
	}
	if item.Kind != "domain" && item.Kind != "entity" {
		if in.Key != nil || in.Aliases != nil {
			return core.ErrInvalid
		}
		return nil
	}
	key := item.Key
	if in.Key != nil {
		key = *in.Key
	} else if key == "" {
		key = sourceKey(item.Name)
	}
	if key != item.Key {
		var used bool
		err := tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM native_sources WHERE deleted=0 AND kind=? AND ifnull(parent_id,'')=? AND source_key=? AND id<>?)", item.Kind, item.ParentID, key, id).Scan(&used)
		if err != nil {
			return err
		}
		if used {
			return core.ErrInvalid
		}
		if _, err := tx.ExecContext(ctx, "UPDATE native_sources SET source_key=? WHERE id=?", key, id); err != nil {
			return err
		}
	}
	aliases := in.Aliases
	if in.Alias != nil {
		aliases = item.Aliases
		if len(aliases) > 0 {
			aliases = aliases[1:]
		}
		if *in.Alias != "" {
			aliases = append([]string{*in.Alias}, aliases...)
		}
	}
	if aliases == nil && in.Alias == nil {
		return nil
	}
	if item.Kind != "entity" {
		return core.ErrInvalid
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM entity_aliases WHERE entity_id=?", id); err != nil {
		return err
	}
	first := ""
	for i, label := range aliases {
		result, err := tx.ExecContext(ctx, "INSERT INTO entity_aliases VALUES(?,?,?) ON CONFLICT(entity_id,label) DO NOTHING", id, i, label)
		if err != nil {
			return err
		}
		if n, err := result.RowsAffected(); err != nil || n != 1 {
			return core.ErrInvalid
		}
		if i == 0 {
			first = label
		}
	}
	_, err = tx.ExecContext(ctx, "UPDATE native_sources SET alias=? WHERE id=?", first, id)
	return err
}
