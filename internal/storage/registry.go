package storage

import (
	"context"
	"database/sql"
	"errors"
	"strings"

	"portfolio/internal/core"
)

func (s *Store) SearchSources(ctx context.Context, owner string, q core.SourceSearch) (core.SourcePage, error) {
	result := core.SourcePage{Items: []core.NativeSource{}}
	if err := verifyOwner(ctx, s.db, owner); err != nil {
		return result, err
	}
	filter := ""
	args := []any{}
	if q.Kind == "managed" {
		filter += " AND kind IN ('folder','file')"
	} else {
		filter += " AND kind=?"
		args = append(args, q.Kind)
	}
	if q.DomainID != "" {
		filter += " AND parent_id=?"
		args = append(args, q.DomainID)
	}
	if q.QualifiedID != "" {
		d, k, _ := strings.Cut(q.QualifiedID, ".")
		filter += " AND source_key=? AND parent_id=(SELECT id FROM native_sources WHERE kind='domain' AND deleted=0 AND source_key=?)"
		args = append(args, k, d)
	}
	if q.Text != "" {
		terms := []string{"instr(lower(n.name),lower(?))>0"}
		args = append(args, q.Text)
		if q.Kind == "entity" {
			terms = append(terms, "EXISTS(SELECT 1 FROM native_sources d WHERE d.id=n.parent_id AND instr(d.source_key||'.'||n.source_key,lower(?))>0)", "EXISTS(SELECT 1 FROM entity_aliases a WHERE a.entity_id=n.id AND instr(lower(a.label),lower(?))>0)")
			args = append(args, q.Text, q.Text)
		} else {
			terms = append(terms, "n.kind=lower(?)", "n.sha256=lower(?)", "CAST(n.size AS TEXT)=?", "EXISTS(SELECT 1 FROM native_sources p WHERE p.id=n.parent_id AND instr(lower(p.name),lower(?))>0)")
			args = append(args, q.Text, q.Text, q.Text, q.Text)
		}
		filter += " AND (" + strings.Join(terms, " OR ") + ")"
	}
	if q.AttributeName != "" {
		op := "a.value=?"
		switch q.ValueType {
		case "integer":
			op = "CAST(a.value AS INTEGER)=CAST(? AS INTEGER)"
		case "decimal":
			op = "portfolio_decimal_key(a.value)=portfolio_decimal_key(?)"
		}
		filter += " AND EXISTS(SELECT 1 FROM native_sources a WHERE a.parent_id=n.id AND a.kind='attribute' AND a.deleted=0 AND a.name=? COLLATE NOCASE AND a.value_type=? AND " + op + ")"
		args = append(args, q.AttributeName, q.ValueType, q.Value)
	}
	query := sourceQuery + filter + " ORDER BY n.name COLLATE NOCASE,n.id LIMIT ? OFFSET ?"
	rows, err := s.db.QueryContext(ctx, query, append(args, q.Limit+1, q.Offset)...)
	if err != nil {
		return result, err
	}
	defer rows.Close()
	for rows.Next() {
		if len(result.Items) == q.Limit {
			result.More = true
			break
		}
		item, err := scanSource(rows)
		if err != nil {
			return result, err
		}
		result.Items = append(result.Items, item)
	}
	result.Ambiguous = q.Text != "" && (result.More || q.Offset > 0 || len(result.Items) > 1)
	return result, rows.Err()
}

const edgeSelect = `SELECT r.id,r.source_id,r.target_id,r.name,r.revision,s.deleted,t.deleted FROM entity_relationships r
 JOIN native_sources s ON s.id=r.source_id JOIN native_sources t ON t.id=r.target_id`

func scanEdge(row interface{ Scan(...any) error }) (core.Relationship, error) {
	var edge core.Relationship
	err := row.Scan(&edge.ID, &edge.SourceID, &edge.TargetID, &edge.Name, &edge.Revision, &edge.SourceMissing, &edge.TargetMissing)
	if errors.Is(err, sql.ErrNoRows) {
		err = core.ErrSourceMissing
	}
	return edge, err
}
func (s *Store) Relationships(ctx context.Context, owner string, q core.EdgeRequest) (core.EdgePage, error) {
	page := core.EdgePage{Items: []core.Relationship{}}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return page, err
	}
	defer tx.Rollback()
	if err := verifyOwner(ctx, tx, owner); err != nil {
		return page, err
	}
	if q.Action == "list" {
		rows, err := tx.QueryContext(ctx, edgeSelect+" WHERE r.deleted=0 AND (source_id=? OR target_id=?) ORDER BY r.id LIMIT ? OFFSET ?", q.EntityID, q.EntityID, q.Limit+1, q.Offset)
		if err != nil {
			return page, err
		}
		defer rows.Close()
		for rows.Next() {
			if len(page.Items) == q.Limit {
				page.More = true
				break
			}
			e, err := scanEdge(rows)
			if err != nil {
				return page, err
			}
			page.Items = append(page.Items, e)
		}
		return page, rows.Err()
	}
	if q.Action != "create" {
		edge, err := scanEdge(tx.QueryRowContext(ctx, edgeSelect+" WHERE r.id=? AND r.deleted=0", q.ID))
		if err != nil {
			return page, err
		}
		if edge.Revision != q.Revision {
			return page, core.ErrConflict
		}
		q.SourceID, q.TargetID = edge.SourceID, edge.TargetID
	}
	if q.Action == "delete" {
		_, err = tx.ExecContext(ctx, "UPDATE entity_relationships SET deleted=1,revision=revision+1 WHERE id=?", q.ID)
	} else {
		for _, ep := range []struct {
			id  string
			rev int64
		}{{q.SourceID, q.SourceRevision}, {q.TargetID, q.TargetRevision}} {
			entity, err := source(ctx, tx, ep.id)
			if err != nil {
				return page, err
			}
			if entity.Kind != "entity" {
				return page, core.ErrInvalid
			}
			if entity.Revision != ep.rev {
				return page, core.ErrConflict
			}
		}
		var dup bool
		if err := tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM entity_relationships WHERE source_id=? AND target_id=? AND name=? AND deleted=0 AND id<>?)", q.SourceID, q.TargetID, q.Name, q.ID).Scan(&dup); err != nil {
			return page, err
		}
		if dup {
			return page, core.ErrInvalid
		}
		if q.Action == "create" {
			q.ID = newID()
			_, err = tx.ExecContext(ctx, "INSERT INTO entity_relationships VALUES(?,?,?,?,1,0)", q.ID, q.SourceID, q.TargetID, q.Name)
		} else {
			_, err = tx.ExecContext(ctx, "UPDATE entity_relationships SET name=?,revision=revision+1 WHERE id=?", q.Name, q.ID)
		}
	}
	if err != nil {
		return page, err
	}
	e, err := scanEdge(tx.QueryRowContext(ctx, edgeSelect+" WHERE r.id=?", q.ID))
	if err != nil {
		return page, err
	}
	page.Items = append(page.Items, e)
	if _, err = tx.ExecContext(ctx, "UPDATE projection_clock SET revision=revision+1 WHERE id=1"); err != nil {
		return page, err
	}
	return page, tx.Commit()
}

func validateRegistryArchive(ctx context.Context, conn *sql.Conn, version int) error {
	var bad bool
	err := conn.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM native_sources WHERE deleted=0 AND kind IN('domain','entity')
	AND (length(source_key) NOT BETWEEN 1 AND 64 OR source_key GLOB '*[^a-z0-9_]*' OR instr(source_key,char(0))>0))
	OR EXISTS(SELECT 1 FROM native_sources e LEFT JOIN native_sources d ON e.parent_id=d.id WHERE e.kind='entity' AND e.deleted=0 AND (d.kind IS NOT 'domain' OR d.deleted IS NOT 0))
	OR EXISTS(SELECT 1 FROM entity_aliases a JOIN native_sources e ON e.id=a.entity_id WHERE e.deleted<>0 OR e.kind<>'entity' OR length(a.label) NOT BETWEEN 1 AND 80 OR trim(a.label)<>a.label)
	OR EXISTS(SELECT 1 FROM native_sources e WHERE e.kind='entity' AND e.deleted=0 AND e.alias<>coalesce((SELECT label FROM entity_aliases a WHERE a.entity_id=e.id AND a.position=0),''))
	OR EXISTS(SELECT 1 FROM entity_aliases GROUP BY entity_id HAVING max(position)+1<>count(*))
	OR EXISTS(SELECT 1 FROM entity_relationships r JOIN native_sources s ON s.id=r.source_id JOIN native_sources t ON t.id=r.target_id WHERE s.kind<>'entity' OR t.kind<>'entity' OR length(r.name) NOT BETWEEN 1 AND 80)
	`).Scan(&bad)
	if err != nil || bad {
		return core.ErrArchive
	}
	if version >= 22 {
		err = conn.QueryRowContext(ctx, `SELECT (SELECT count(*) FROM countdown)<>1 OR EXISTS(
		SELECT 1 FROM context_links l JOIN native_sources t ON t.id=l.target_id WHERE length(l.label)>80
		OR t.kind NOT IN ('entity','file','folder')
		OR (l.context='overlay' AND (l.owner_id<>'' OR t.kind='entity'))
		OR (l.context IN ('reminders','notes') AND t.kind<>'entity')
		OR (l.context='reminders' AND NOT EXISTS(SELECT 1 FROM reminders r WHERE r.id=l.owner_id AND r.deleted=0))
		OR (l.context IN ('skills','interests','notes') AND NOT EXISTS(SELECT 1 FROM directory_entries d WHERE d.id=l.owner_id AND d.tree=l.context AND d.deleted=0)))`).Scan(&bad)
		if err != nil || bad {
			return core.ErrArchive
		}
	}
	fields := "SELECT id,name FROM entity_relationships UNION ALL SELECT entity_id,label FROM entity_aliases"
	if version >= 22 {
		fields += " UNION ALL SELECT id,label FROM context_links"
	}
	if version >= 23 {
		fields += " UNION ALL SELECT run_id,'' FROM countdown WHERE state<>'idle' UNION ALL SELECT run_id,'' FROM countdown_delivery"
	}
	if version >= 24 {
		fields += " UNION ALL SELECT run_id,'' FROM countdown_pending"
	}
	rows, err := conn.QueryContext(ctx, fields)
	if err != nil {
		return core.ErrArchive
	}
	defer rows.Close()
	for rows.Next() {
		var id, label string
		if err := rows.Scan(&id, &label); err != nil || !uuid7.MatchString(id) || label != "" && (!validTitle(label) || strings.TrimSpace(label) != label) {
			return core.ErrArchive
		}
	}
	if rows.Err() != nil {
		return core.ErrArchive
	}
	return nil
}
