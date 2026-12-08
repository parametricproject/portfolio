package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"time"

	"portfolio/internal/core"
)

// Only registered UUIDs reach storage. Each open verifies the directory,
// SQLite application ID, schema version and profile ownership.
func (s *Store) profileDB(ctx context.Context, id, name string, create bool) (*sql.DB, error) {
	if !uuid7.MatchString(id) {
		return nil, core.ErrInvalid
	}
	if err := privateDir(s.root); err != nil {
		return nil, err
	}
	dir := filepath.Join(s.root, id)
	if !create {
		if _, err := os.Lstat(dir); err != nil {
			return nil, err
		}
	}
	if err := privateDir(dir); err != nil {
		return nil, err
	}
	db, err := openDB(filepath.Join(dir, "profile.sqlite3"), create)
	if err != nil {
		return nil, err
	}
	if err = preserveCompositionBeforeUpgrade(ctx, db, dir); err != nil {
		db.Close()
		return nil, err
	}
	if err = initialize(ctx, db, id, name, create); err != nil {
		db.Close()
		return nil, err
	}
	if err = recoverFiles(ctx, db, s.root, id); err != nil {
		db.Close()
		return nil, err
	}
	return db, nil
}
func (s *Store) registered(ctx context.Context, id string) (bool, error) {
	var active bool
	err := s.reg.QueryRowContext(ctx, "SELECT active FROM profiles WHERE id=? AND state='ready'", id).Scan(&active)
	if errors.Is(err, sql.ErrNoRows) {
		return false, core.ErrInvalid
	}
	return active, err
}
func (s *Store) List(ctx context.Context) ([]core.Profile, error) {
	if s.installation != nil {
		profiles, err := s.installation.List(ctx)
		for i := range profiles {
			if err != nil {
				break
			}
			profiles[i].Generation, err = s.Generation(ctx, profiles[i].ID)
		}
		return profiles, err
	}
	if err := s.recoverChanges(ctx); err != nil {
		return nil, err
	}
	rows, err := s.reg.QueryContext(ctx, "SELECT id,active FROM profiles WHERE state='ready' ORDER BY active DESC,id")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var items []core.Profile
	for rows.Next() {
		var id string
		var active bool
		if err = rows.Scan(&id, &active); err != nil {
			return nil, err
		}
		db := s.db
		if !active {
			db, err = s.profileDB(ctx, id, "", false)
			if err != nil {
				// An unavailable inactive database must not lock the consumer out
				// of a healthy active profile. Revision zero disables mutations.
				items = append(items, core.Profile{ID: id})
				continue
			}
		}
		p, err := read(ctx, db, id)
		if !active {
			db.Close()
		}
		if err != nil {
			return nil, err
		}
		items = append(items, p)
	}
	return items, rows.Err()
}

// AvailableProfiles reads healthy profile files independently during maintenance.
// The installation handle can be changing generations on a different goroutine.
func (s *Store) AvailableProfiles(ctx context.Context, frozen map[string]bool) ([]core.Profile, error) {
	rows, err := s.reg.QueryContext(ctx, "SELECT p.id,g.generation FROM profiles p JOIN profile_generations g ON p.id=g.profile_id WHERE p.state='ready' ORDER BY p.active DESC,p.id")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	profiles := make([]core.Profile, 0)
	for rows.Next() {
		var id, generation string
		if err := rows.Scan(&id, &generation); err != nil {
			return nil, err
		}
		if frozen[id] {
			continue
		}
		db, err := s.profileDB(ctx, id, "", false)
		if err != nil {
			profiles = append(profiles, core.Profile{ID: id, Generation: generation})
			continue
		}
		p, err := read(ctx, db, id)
		db.Close()
		if err != nil {
			return nil, err
		}
		p.Generation = generation
		profiles = append(profiles, p)
	}
	return profiles, rows.Err()
}
func (s *Store) Create(ctx context.Context, name string) (core.Profile, error) {
	if s.installation != nil {
		return s.installation.Create(ctx, name)
	}
	id := newID()
	_, err := s.reg.ExecContext(ctx, "INSERT INTO profile_changes VALUES(?,'create',?,?)", id, name, time.Now().UTC().Format(time.RFC3339Nano))
	if err != nil {
		return core.Profile{}, err
	}
	if err = s.recoverChanges(ctx); err != nil {
		return core.Profile{}, err
	}
	return core.Profile{ID: id, Name: name, Revision: 1}, nil
}
func (s *Store) Switch(ctx context.Context, id string) (core.Profile, error) {
	active, err := s.registered(ctx, id)
	if err != nil {
		return core.Profile{}, err
	}
	if active {
		return s.Read(ctx, id)
	}
	db, err := s.profileDB(ctx, id, "", false)
	if err != nil {
		return core.Profile{}, err
	}
	p, err := read(ctx, db, id)
	if err != nil {
		db.Close()
		return core.Profile{}, err
	}
	tx, err := s.reg.BeginTx(ctx, nil)
	if err != nil {
		db.Close()
		return core.Profile{}, err
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, "UPDATE profiles SET active=0 WHERE active=1"); err == nil {
		_, err = tx.ExecContext(ctx, "UPDATE profiles SET active=1 WHERE id=?", id)
	}
	if err == nil {
		err = tx.Commit()
	}
	if err != nil {
		db.Close()
		return core.Profile{}, err
	}
	old := s.db
	s.previews = nil
	s.db = db
	old.Close()
	return p, nil
}
func (s *Store) Delete(ctx context.Context, id, confirmation string, revision int64) error {
	return s.DeleteScopedProfile(ctx, id, "", confirmation, revision)
}
func (s *Store) DeleteScopedProfile(ctx context.Context, id, fallback, confirmation string, revision int64) error {
	active, err := s.registered(ctx, id)
	if err != nil {
		return err
	}
	if active && (fallback == "" || fallback == id) {
		return core.ErrInvalid
	}
	db, err := s.profileDB(ctx, id, "", false)
	if err != nil {
		return err
	}
	p, err := read(ctx, db, id)
	db.Close()
	if err != nil {
		return err
	}
	if confirmation != p.Name || p.Revision != revision {
		return core.ErrConflict
	}
	var next *sql.DB
	if active {
		next, err = s.profileDB(ctx, fallback, "", false)
		if err != nil {
			return err
		}
		defer func() {
			if next != nil {
				next.Close()
			}
		}()
	}
	tx, err := s.reg.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if active {
		if _, err = tx.ExecContext(ctx, "UPDATE profiles SET active=0 WHERE id=?", id); err != nil {
			return err
		}
		r, e := tx.ExecContext(ctx, "UPDATE profiles SET active=1 WHERE id=? AND state='ready'", fallback)
		if e != nil {
			return e
		}
		n, e := r.RowsAffected()
		if e != nil {
			return e
		}
		if n != 1 {
			return core.ErrOwnership
		}
	}
	if _, err = tx.ExecContext(ctx, "INSERT INTO profile_changes(id,operation,changed_at) VALUES(?,'delete',?)", id, time.Now().UTC().Format(time.RFC3339Nano)); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, "DELETE FROM profiles WHERE id=? AND active=0", id); err != nil {
		return err
	}
	if err = tx.Commit(); err != nil {
		return err
	}
	if active {
		old := s.db
		s.db = next
		next = nil
		s.previews = nil
		old.Close()
	}
	return s.recoverChanges(ctx)
}

// Intent is committed before touching a profile directory. Replaying a
// completed filesystem step is safe after interruption. Deletion keeps only
// the identity and timestamp in the installation registry.
func (s *Store) recoverChanges(ctx context.Context) error {
	for {
		var id, op, name string
		err := s.reg.QueryRowContext(ctx, "SELECT id,operation,name FROM profile_changes WHERE operation!='deleted' ORDER BY id LIMIT 1").Scan(&id, &op, &name)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		if !uuid7.MatchString(id) {
			return core.ErrInvalid
		}
		if op == "delete" {
			var count int
			if err = s.reg.QueryRowContext(ctx, "SELECT count(*) FROM profiles WHERE id=?", id).Scan(&count); err != nil {
				return err
			}
			if count != 0 {
				return core.ErrConflict
			}
			if err = privateDir(s.root); err != nil {
				return err
			}
			if err = os.RemoveAll(filepath.Join(s.root, id)); err != nil {
				return err
			}
			if err = syncDirectory(s.root); err != nil {
				return err
			}
			if _, err = s.reg.ExecContext(ctx, "UPDATE profile_changes SET operation='deleted' WHERE id=?", id); err != nil {
				return err
			}
			continue
		}
		db, err := s.profileDB(ctx, id, name, true)
		if err != nil {
			return err
		}
		db.Close()
		if err = syncDirectory(s.root); err != nil {
			return err
		}
		if err = s.finishCreate(ctx, id); err != nil {
			return err
		}
	}
}
func (s *Store) finishCreate(ctx context.Context, id string) error {
	tx, err := s.reg.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, "INSERT INTO profiles VALUES(?,'ready',0)", id); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, "DELETE FROM profile_changes WHERE id=?", id); err != nil {
		return err
	}
	return tx.Commit()
}
func (s *Store) Preferences(ctx context.Context, id string) (core.Preferences, error) {
	p := core.Defaults()
	var bindings sql.NullString
	var revision, hints sql.NullInt64
	err := s.db.QueryRowContext(ctx, "SELECT bindings,preferences.revision,overlay_hints,coalesce(notification_time,'09:00') FROM profile LEFT JOIN preferences ON profile_id=id WHERE id=?", id).Scan(&bindings, &revision, &hints, &p.NotificationTime)
	if errors.Is(err, sql.ErrNoRows) {
		return p, core.ErrOwnership
	}
	if err != nil || !bindings.Valid {
		return p, err
	}
	p.Bindings = nil
	err = json.Unmarshal([]byte(bindings.String), &p.Bindings)
	p.Revision = revision.Int64
	p.ShowOverlayHints = hints.Int64 == 1
	return p, err
}
func (s *Store) SavePreferences(ctx context.Context, id string, p core.Preferences) (core.Preferences, error) {
	data, err := json.Marshal(p.Bindings)
	if err != nil {
		return p, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return p, err
	}
	defer tx.Rollback()
	var revision int64
	var clock string
	err = tx.QueryRowContext(ctx, "SELECT coalesce(preferences.revision,0),coalesce(notification_time,'09:00') FROM profile LEFT JOIN preferences ON profile_id=id WHERE id=?", id).Scan(&revision, &clock)
	if p.NotificationTime == "" {
		p.NotificationTime = clock
	}
	if errors.Is(err, sql.ErrNoRows) {
		return p, core.ErrOwnership
	}
	if err != nil {
		return p, err
	}
	if revision != p.Revision {
		return p, core.ErrConflict
	}
	p.Revision++
	_, err = tx.ExecContext(ctx, "INSERT INTO preferences VALUES(?,?,?,?,?) ON CONFLICT(profile_id) DO UPDATE SET bindings=excluded.bindings,overlay_hints=excluded.overlay_hints,revision=excluded.revision,notification_time=excluded.notification_time", id, string(data), p.ShowOverlayHints, p.Revision, p.NotificationTime)
	if err != nil {
		return p, err
	}
	return p, tx.Commit()
}
func (s *Store) DatabaseBytes(ctx context.Context) (int64, error) {
	var size int64
	err := s.db.QueryRowContext(ctx, "SELECT page_count*page_size FROM pragma_page_count(),pragma_page_size()").Scan(&size)
	return size, err
}

func syncDirectory(path string) error {
	dir, err := os.Open(path)
	if err != nil {
		return err
	}
	defer dir.Close()
	return dir.Sync()
}

func (s *Store) Generation(ctx context.Context, id string) (string, error) {
	var generation string
	err := s.reg.QueryRowContext(ctx, "SELECT g.generation FROM profile_generations g JOIN profiles p ON p.id=g.profile_id WHERE p.state='ready' AND p.id=?", id).Scan(&generation)
	if errors.Is(err, sql.ErrNoRows) {
		return "", core.ErrOwnership
	}
	return generation, err
}

// WithProfile borrows one profile database for the duration of a serialized
// primary dispatch. Never switch the standalone selection or retain this menu.
func (s *Store) WithProfile(ctx context.Context, nav *core.ClientNavigation, fn func(*core.Menu) error) error {
	id := nav.Scope.ProfileID
	actual, err := s.Generation(ctx, id)
	if err != nil {
		return err
	}
	if actual != nav.Scope.Generation {
		return core.ErrConflict
	}
	db, err := s.profileDB(ctx, id, "", false)
	if err != nil {
		return err
	}
	defer db.Close()
	scoped := &Store{reg: s.reg, root: s.root, db: db, client: nav, installation: s}
	m := core.NewClientMenu(nav, scoped)
	err = fn(m)
	nav.Environment = m.Environment()
	return err
}

func (s *Store) RegisterContext(ctx context.Context, id, profile string) error {
	generation, err := s.Generation(ctx, profile)
	if err != nil {
		return err
	}
	return s.RegisterWork(ctx, core.ClientContext{ContextID: id, ProfileID: profile, Generation: generation}, core.DeviceInfo{}, "")
}

func (s *Store) RegisterWork(ctx context.Context, scope core.ClientContext, device core.DeviceInfo, at string) error {
	res, err := s.reg.ExecContext(ctx, `INSERT INTO client_contexts(id,profile_id,generation,device_label,device_description,last_activity)
 SELECT ?,?,?,?,?,? WHERE (SELECT count(*) FROM client_contexts)<512 AND EXISTS
 (SELECT 1 FROM profiles p JOIN profile_generations g ON g.profile_id=p.id WHERE p.state='ready' AND p.id=? AND g.generation=?)`, scope.ContextID, scope.ProfileID, scope.Generation, device.DeviceLabel, device.DeviceDescription, at, scope.ProfileID, scope.Generation)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err == nil && n != 1 {
		return core.ErrCapacity
	}
	return err
}

func (s *Store) ContextProfile(ctx context.Context, id string) (string, error) {
	var profile string
	err := s.reg.QueryRowContext(ctx, "SELECT profile_id FROM client_contexts WHERE id=?", id).Scan(&profile)
	if errors.Is(err, sql.ErrNoRows) {
		return "", core.ErrOwnership
	}
	return profile, err
}

func (s *Store) DiscardContext(ctx context.Context, id string) error {
	profile, err := s.ContextProfile(ctx, id)
	if err != nil {
		return err
	}
	if err = s.checkPendingContext(ctx, id, profile); err != nil {
		return err
	}
	_, err = s.reg.ExecContext(ctx, "DELETE FROM client_contexts WHERE id=?", id)
	return err
}

func (s *Store) SelectContextProfile(ctx context.Context, id, previous, profile string) error {
	if err := s.checkPendingContext(ctx, id, previous); err != nil {
		return err
	}
	res, err := s.reg.ExecContext(ctx, "UPDATE client_contexts SET location='{}',generation='',profile_id=? WHERE id=? AND profile_id=? AND EXISTS(SELECT 1 FROM profiles WHERE id=? AND state='ready')", profile, id, previous, profile)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err == nil && n != 1 {
		return core.ErrConflict
	}
	return err
}

func (s *Store) ContextBindings(ctx context.Context) ([]core.ContextBinding, error) {
	rows, err := s.reg.QueryContext(ctx, "SELECT id,profile_id FROM client_contexts ORDER BY profile_id,id")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []core.ContextBinding{}
	for rows.Next() {
		var b core.ContextBinding
		if err = rows.Scan(&b.ContextID, &b.ProfileID); err != nil {
			return nil, err
		}
		result = append(result, b)
	}
	return result, rows.Err()
}

func (s *Store) checkPendingContext(ctx context.Context, id, profile string) error {
	db, err := s.profileDB(ctx, profile, "", false)
	if err != nil {
		return err
	}
	defer db.Close()
	var pending bool
	err = db.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM projects WHERE profile_id=? AND initiation_context=? AND initiated=1 AND deleted=0)", profile, id).Scan(&pending)
	if err == nil && pending {
		return core.ErrEnvironment
	}
	return err
}

func (s *Store) RegistryReady(ctx context.Context) error {
	var ready bool
	err := s.reg.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM profiles WHERE active=1 AND state='ready')").Scan(&ready)
	if err == nil && !ready {
		return core.ErrOwnership
	}
	return err
}
