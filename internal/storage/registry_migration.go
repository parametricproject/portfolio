package storage

import (
	"context"
	"database/sql"
	"strconv"
	"strings"
)

// sourceKey maps an arbitrary display label to a portable lookup component.
func sourceKey(label string) string {
	var b strings.Builder
	for _, c := range label {
		if c >= 'A' && c <= 'Z' {
			c += 'a' - 'A'
		}
		if c >= 'a' && c <= 'z' || c >= '0' && c <= '9' {
			b.WriteRune(c)
		} else if b.Len() > 0 && b.String()[b.Len()-1] != '_' {
			b.WriteByte('_')
		}
		if b.Len() == 64 {
			break
		}
	}
	if key := strings.TrimRight(b.String(), "_"); key != "" {
		return key
	}
	return "item"
}

func migrateRegistry(ctx context.Context, tx *sql.Tx) error {
	_, err := tx.ExecContext(ctx, `ALTER TABLE native_sources ADD COLUMN source_key TEXT NOT NULL DEFAULT '';
DROP INDEX live_source_name;
CREATE UNIQUE INDEX live_source_name ON native_sources(kind,ifnull(parent_id,''),name COLLATE NOCASE)
 WHERE deleted=0 AND kind NOT IN ('domain','entity');
CREATE UNIQUE INDEX live_source_key ON native_sources(kind,ifnull(parent_id,''),source_key)
 WHERE deleted=0 AND kind IN ('domain','entity') AND source_key<>'';
CREATE TABLE entity_aliases(entity_id TEXT NOT NULL REFERENCES native_sources(id),position INTEGER NOT NULL CHECK(position BETWEEN 0 AND 31),
 label TEXT NOT NULL COLLATE NOCASE,PRIMARY KEY(entity_id,position),UNIQUE(entity_id,label)) STRICT;
CREATE INDEX alias_lookup ON entity_aliases(label,entity_id);
INSERT INTO entity_aliases SELECT id,0,alias FROM native_sources WHERE kind='entity' AND deleted=0 AND alias<>'';
CREATE TABLE entity_relationships(id TEXT PRIMARY KEY NOT NULL, source_id TEXT NOT NULL REFERENCES native_sources(id),
 target_id TEXT NOT NULL REFERENCES native_sources(id), name TEXT NOT NULL COLLATE NOCASE,revision INTEGER NOT NULL CHECK(revision>0),
 deleted INTEGER NOT NULL CHECK(deleted IN(0,1)), CHECK(source_id<>target_id)) STRICT;
CREATE UNIQUE INDEX active_edge ON entity_relationships(source_id,target_id,name) WHERE deleted=0;
CREATE INDEX inbound_edge ON entity_relationships(target_id,deleted,id);`)
	if err != nil {
		return err
	}
	// Keyset pagination also bounds memory for large legacy registries.
	after := ""
	for {
		var id, name, parent, kind string
		err := tx.QueryRowContext(ctx, `SELECT id,name,ifnull(parent_id,''),kind FROM native_sources WHERE deleted=0
			AND kind IN ('domain','entity') AND id>? ORDER BY id LIMIT 1`, after).Scan(&id, &name, &parent, &kind)
		if err == sql.ErrNoRows {
			return nil
		}
		if err != nil {
			return err
		}
		key := sourceKey(name)
		for attempt := 1; ; attempt++ {
			var used bool
			if err := tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM native_sources WHERE deleted=0 AND kind=? AND ifnull(parent_id,'')=? AND source_key=?)", kind, parent, key).Scan(&used); err != nil {
				return err
			}
			if !used {
				break
			}
			key = strings.ReplaceAll(id, "-", "") + "_" + strconv.Itoa(attempt)
		}
		if _, err := tx.ExecContext(ctx, "UPDATE native_sources SET source_key=? WHERE id=?", key, id); err != nil {
			return err
		}
		after = id
	}
}
