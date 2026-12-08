// Package storage implements the private installation registry and profile databases.
package storage

import (
	"context"
	"crypto/rand"
	"database/sql"
	_ "embed"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"syscall"
	"time"

	_ "modernc.org/sqlite"

	"portfolio/internal/core"
)

//go:embed registry.sql
var registrySchema string

//go:embed profile.sql
var profileSchema string

//go:embed project-work.sql
var projectWorkUpgrade string

//go:embed elements.sql
var elementUpgrade string

//go:embed changes.sql
var registryUpgrade string

//go:embed preferences.sql
var profileUpgrade string

//go:embed notes-reminders.sql
var notesReminderUpgrade string

//go:embed projects.sql
var projectUpgrade string

//go:embed directories.sql
var directoryUpgrade string

var uuid7 = regexp.MustCompile("^[0-9a-f]{8}-[0-9a-f]{4}-7[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$")

func newID() string {
	var b [16]byte
	rand.Read(b[:])
	t := time.Now().UnixMilli()
	for i := 5; i >= 0; i-- {
		b[i] = byte(t)
		t >>= 8
	}
	b[6] = b[6]&15 | 0x70
	b[8] = b[8]&63 | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[:4], b[4:6], b[6:8], b[8:10], b[10:])
}

func privateDir(path string) error {
	if err := os.Mkdir(path, 0700); err != nil && !errors.Is(err, os.ErrExist) {
		return err
	}
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if !info.IsDir() || info.Mode().Perm() != 0700 {
		return fmt.Errorf("expected private directory: %s", path)
	}
	return nil
}

func openDB(path string, create bool) (*sql.DB, error) {
	for _, suffix := range []string{"", "-wal", "-shm", "-journal"} {
		info, err := os.Lstat(path + suffix)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		if !info.Mode().IsRegular() || info.Mode().Perm() != 0600 {
			return nil, errors.New("unsafe database file or permissions")
		}
	}
	flags := os.O_RDWR
	if create {
		flags |= os.O_CREATE
	}
	f, err := os.OpenFile(path, flags, 0600)
	if err != nil {
		return nil, err
	}
	if err = f.Close(); err != nil {
		return nil, err
	}
	uri := url.URL{Scheme: "file", Path: path}
	q := url.Values{"mode": {"rw"}, "_txlock": {"immediate"}, "_pragma": {"busy_timeout(3000)", "foreign_keys(1)", "journal_mode(WAL)", "synchronous(FULL)"}}
	uri.RawQuery = q.Encode()
	db, err := sql.Open("sqlite", uri.String())
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	return db, nil
}

// Version zero is accepted only for a new, empty database. DDL, identity and
// version become visible together. Each database has its own application ID.
//
//go:embed h_utilities.sql
var utilityUpgrade string

const profileVersion = 26

func migrate(ctx context.Context, tx *sql.Tx, kind int, schema string, allowInit bool) error {
	latest := 9
	if kind == 0x504f5250 {
		latest = profileVersion
	}
	return migrateTo(ctx, tx, kind, schema, allowInit, latest)
}
func migrateTo(ctx context.Context, tx *sql.Tx, kind int, schema string, allowInit bool, latest int) error {
	var version, app int
	if err := tx.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version); err != nil {
		return err
	}
	if err := tx.QueryRowContext(ctx, "PRAGMA application_id").Scan(&app); err != nil {
		return err
	}
	var mode string
	if err := tx.QueryRowContext(ctx, "PRAGMA journal_mode").Scan(&mode); err != nil {
		return err
	}
	if mode != "wal" {
		return errors.New("database requires WAL mode")
	}

	if version == 0 && app == 0 && allowInit {
		var count int
		if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM sqlite_schema").Scan(&count); err != nil {
			return err
		}
		if count != 0 {
			return errors.New("unexpected unversioned schema")
		}
		if _, err := tx.ExecContext(ctx, schema); err != nil {
			return err
		}
		version = 1
	} else if app != kind || version < 1 || version > latest {
		return errors.New("unsupported or damaged Portfolio database")
	}
	if version == latest {
		return nil
	}
	if version == 1 {
		upgrade := profileUpgrade
		if kind == 0x504f5252 {
			upgrade = registryUpgrade
		}
		if _, err := tx.ExecContext(ctx, upgrade); err != nil {
			return err
		}
	}
	if kind == 0x504f5252 && version < 3 {
		if _, err := tx.ExecContext(ctx, `CREATE TABLE rollback_generations(profile_id TEXT PRIMARY KEY REFERENCES profiles(id) ON DELETE CASCADE,generation TEXT NOT NULL UNIQUE) STRICT;
 CREATE TABLE recovery_status(profile_id TEXT PRIMARY KEY, outcome TEXT NOT NULL, at TEXT NOT NULL) STRICT;
 CREATE TABLE restore_intent(singleton INTEGER PRIMARY KEY CHECK(singleton=1),profile_id TEXT NOT NULL,incoming TEXT NOT NULL,outgoing TEXT NOT NULL) STRICT;`); err != nil {
			return err
		}
	}
	if kind == 0x504f5252 && version < 4 && latest >= 4 {
		if _, err := tx.ExecContext(ctx, "CREATE TABLE agreement_assent(id TEXT NOT NULL, revision TEXT NOT NULL, hash TEXT NOT NULL, accepted_at TEXT NOT NULL, PRIMARY KEY(id,revision,hash)) STRICT"); err != nil {
			return err
		}
	}
	if kind == 0x504f5252 && version < 5 && latest >= 5 {
		if _, err := tx.ExecContext(ctx, `CREATE TABLE profile_generations(profile_id TEXT PRIMARY KEY REFERENCES profiles(id) ON DELETE CASCADE, generation TEXT NOT NULL) STRICT;
        INSERT INTO profile_generations SELECT id,id FROM profiles;
        CREATE TRIGGER create_profile_generation AFTER INSERT ON profiles BEGIN INSERT INTO profile_generations VALUES(NEW.id,NEW.id); END;`); err != nil {
			return err
		}
	}
	if kind == 0x504f5252 && version < 6 && latest >= 6 {
		if _, err := tx.ExecContext(ctx, `CREATE TABLE host_owner(singleton INTEGER PRIMARY KEY CHECK(singleton=1),salt BLOB NOT NULL CHECK(length(salt)=16),verifier BLOB NOT NULL CHECK(length(verifier)=32),version INTEGER NOT NULL CHECK(version>0)) STRICT`); err != nil {
			return err
		}
	}
	if kind == 0x504f5252 && version < 7 && latest >= 7 {
		if _, err := tx.ExecContext(ctx, `CREATE TABLE client_contexts(id TEXT PRIMARY KEY,profile_id TEXT NOT NULL REFERENCES profiles(id) ON DELETE CASCADE) STRICT;`); err != nil {
			return err
		}
	}
	if kind == 0x504f5252 && version < 8 && latest >= 8 {
		_, err := tx.ExecContext(ctx, `CREATE TABLE installation(singleton INTEGER PRIMARY KEY CHECK(singleton=1), installation_id TEXT NOT NULL, owner_id TEXT NOT NULL, http_hours INTEGER NOT NULL DEFAULT 8, protected_hours INTEGER NOT NULL DEFAULT 24, remembered_hours INTEGER NOT NULL DEFAULT 720, https_required INTEGER NOT NULL DEFAULT 0) STRICT;
        CREATE TABLE setup_grant(singleton INTEGER PRIMARY KEY CHECK(singleton=1), digest BLOB NOT NULL, expires INTEGER NOT NULL) STRICT;
        INSERT INTO installation(singleton,installation_id,owner_id) VALUES(1,?,?)`, newID(), newID())
		if err != nil {
			return err
		}
	}
	if kind == 0x504f5252 && version < 9 && latest >= 9 {
		if _, err := tx.ExecContext(ctx, `ALTER TABLE client_contexts ADD COLUMN generation TEXT NOT NULL DEFAULT '';
        ALTER TABLE client_contexts ADD COLUMN location TEXT NOT NULL DEFAULT '{}';
        ALTER TABLE client_contexts ADD COLUMN device_description TEXT NOT NULL DEFAULT '';
        ALTER TABLE client_contexts ADD COLUMN device_label TEXT NOT NULL DEFAULT '';
        ALTER TABLE client_contexts ADD COLUMN last_activity TEXT NOT NULL DEFAULT '';`); err != nil {
			return err
		}
	}
	if kind == 0x504f5250 && version < 3 {
		if _, err := tx.ExecContext(ctx, directoryUpgrade); err != nil {
			return err
		}
	}
	if kind == 0x504f5250 && version < 4 {
		if _, err := tx.ExecContext(ctx, notesReminderUpgrade); err != nil {
			return err
		}
	}
	if kind == 0x504f5250 && version < 5 {
		// Copy prior titles verbatim without changing identity, position or timestamps.
		if _, err := tx.ExecContext(ctx, `ALTER TABLE directory_entries ADD COLUMN original_title TEXT NOT NULL DEFAULT '';
          UPDATE directory_entries SET original_title=label WHERE tree='notes' AND kind='text' AND deleted=0;`); err != nil {
			return err
		}
	}
	if kind == 0x504f5250 && version < 6 {
		if _, err := tx.ExecContext(ctx, projectUpgrade); err != nil {
			return err
		}
	}
	if kind == 0x504f5250 && version < 7 {
		if _, err := tx.ExecContext(ctx, `ALTER TABLE directory_versions ADD COLUMN quick_note_destination TEXT;
  CREATE TRIGGER clear_quick_note_destination AFTER UPDATE OF deleted ON directory_entries
  WHEN NEW.tree='notes' AND NEW.deleted=1 AND OLD.deleted=0 BEGIN
   UPDATE directory_versions SET quick_note_destination=NULL
    WHERE profile_id=NEW.profile_id AND tree='notes' AND quick_note_destination=NEW.id;
  END;`); err != nil {
			return err
		}
	}
	if kind == 0x504f5250 && version < 8 {
		if err := migrateWorkspaces(ctx, tx); err != nil {
			return err
		}
	}
	if kind == 0x504f5250 && version < 9 {
		if _, err := tx.ExecContext(ctx, `ALTER TABLE workspaces ADD COLUMN viewport_x INTEGER NOT NULL DEFAULT 0 CHECK(viewport_x BETWEEN 0 AND 1099511627776);
  ALTER TABLE workspaces ADD COLUMN viewport_zoom INTEGER NOT NULL DEFAULT 100 CHECK(viewport_zoom BETWEEN 50 AND 200);
  ALTER TABLE workspaces ADD COLUMN viewport_revision INTEGER NOT NULL DEFAULT 1 CHECK(viewport_revision>=1);
  CREATE TRIGGER clear_deleted_viewport AFTER UPDATE OF deleted ON workspaces WHEN NEW.deleted=1 AND OLD.deleted=0 BEGIN
    UPDATE workspaces SET viewport_x=0,viewport_zoom=100,viewport_revision=viewport_revision+1 WHERE id=NEW.id;
  END;`); err != nil {
			return err
		}
	}
	if kind == 0x504f5250 && version < 10 {
		// Schema 9 recorded fit-relative zoom without the screen size. Keep that
		// value until the GUI can convert it on the first measured open.
		if _, err := tx.ExecContext(ctx, `ALTER TABLE workspaces ADD COLUMN viewport_y INTEGER NOT NULL DEFAULT 0 CHECK(viewport_y BETWEEN 0 AND 1079);
  ALTER TABLE workspaces ADD COLUMN viewport_height INTEGER NOT NULL DEFAULT 0 CHECK(viewport_height>=0);
  ALTER TABLE workspaces ADD COLUMN viewport_scale REAL CHECK(
    (viewport_scale IS NULL AND viewport_height=0 AND viewport_y=0) OR
    (viewport_scale IS NOT NULL AND viewport_height>0 AND viewport_scale BETWEEN viewport_height/1080.0 AND 4*(viewport_height/1080.0)
     AND viewport_y<=max(0,1080-viewport_height/viewport_scale)));
  DROP TRIGGER clear_deleted_viewport;
  CREATE TRIGGER clear_deleted_viewport AFTER UPDATE OF deleted ON workspaces WHEN NEW.deleted=1 AND OLD.deleted=0 BEGIN
    UPDATE workspaces SET viewport_x=0,viewport_y=0,viewport_scale=NULL,viewport_height=0,viewport_zoom=100,viewport_revision=viewport_revision+1 WHERE id=NEW.id;
  END;`); err != nil {
			return err
		}
	}
	if kind == 0x504f5250 && version < 11 {
		if _, err := tx.ExecContext(ctx, focusUpgrade); err != nil {
			return err
		}
	}
	if kind == 0x504f5250 && version < 12 {
		if _, err := tx.ExecContext(ctx, `ALTER TABLE projects ADD COLUMN initiated INTEGER NOT NULL DEFAULT 0 CHECK(initiated IN (0,1));
        CREATE UNIQUE INDEX one_initiation ON projects(profile_id) WHERE initiated=1 AND deleted=0;
        ALTER TABLE genesis_receipts ADD COLUMN first_in_project INTEGER NOT NULL DEFAULT 0 CHECK(first_in_project IN (0,1));`); err != nil {
			return err
		}
	}
	if kind == 0x504f5250 && version < 13 {
		if _, err := tx.ExecContext(ctx, projectFolderUpgrade); err != nil {
			return err
		}
	}
	if kind == 0x504f5250 && version < 14 {
		if _, err := tx.ExecContext(ctx, elementUpgrade); err != nil {
			return err
		}
	}
	if kind == 0x504f5250 && version < 15 {
		if _, err := tx.ExecContext(ctx, projectWorkUpgrade); err != nil {
			return err
		}
	}
	if kind == 0x504f5250 && version < 16 && latest >= 16 {
		if _, err := tx.ExecContext(ctx, `INSERT INTO element_types VALUES ('wb01.kanban'),('wb03.table');
 CREATE TABLE structured_children(id TEXT PRIMARY KEY,element_id TEXT NOT NULL REFERENCES focus_elements(id) ON DELETE CASCADE) STRICT;
 CREATE INDEX structured_owner ON structured_children(element_id);
 CREATE TABLE profile_delivery(reminder_id TEXT NOT NULL REFERENCES reminders(id) ON DELETE CASCADE, occurrence TEXT NOT NULL, PRIMARY KEY(reminder_id,occurrence)) STRICT;
 INSERT INTO profile_delivery SELECT id,CASE WHEN date_only<>'' THEN date_only ELSE CAST(due AS TEXT) END FROM reminders WHERE notified=1 AND due IS NOT NULL;`); err != nil {
			return err
		}
	}
	if kind == 0x504f5250 && version < 17 && latest >= 17 {
		if err := migrateEmptyFocus(ctx, tx); err != nil {
			return err
		}
	}
	if kind == 0x504f5250 && version < 18 && latest >= 18 {
		if _, err := tx.ExecContext(ctx, `INSERT INTO element_types VALUES('wb04.draw'),('wb06.image');
 CREATE TABLE media_pending(id TEXT PRIMARY KEY,name TEXT NOT NULL,parent TEXT NOT NULL,bytes INTEGER NOT NULL DEFAULT -1,digest TEXT NOT NULL DEFAULT '') STRICT;`); err != nil {
			return err
		}
	}
	if kind == 0x504f5250 && version < 19 && latest >= 19 {
		if _, err := tx.ExecContext(ctx, inkUpgrade); err != nil {
			return err
		}
	}
	if kind == 0x504f5250 && version < 20 && latest >= 20 {
		if _, err := tx.ExecContext(ctx, sheetUpgrade); err != nil {
			return err
		}
	}
	if kind == 0x504f5250 && version < 21 && latest >= 21 {
		if err := migrateRegistry(ctx, tx); err != nil {
			return err
		}
	}
	if kind == 0x504f5250 && version < 22 && latest >= 22 {
		if _, err := tx.ExecContext(ctx, utilityUpgrade); err != nil {
			return err
		}
	}
	if kind == 0x504f5250 && version < 23 && latest >= 23 {
		if _, err := tx.ExecContext(ctx, `ALTER TABLE countdown ADD COLUMN run_id TEXT NOT NULL DEFAULT '';
            CREATE TABLE countdown_delivery(run_id TEXT PRIMARY KEY NOT NULL) STRICT;`); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "UPDATE countdown SET run_id=? WHERE state<>'idle'", newID()); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "INSERT INTO countdown_delivery SELECT run_id FROM countdown WHERE state='completed'"); err != nil {
			return err
		}
	}
	if kind == 0x504f5250 && version < 24 && latest >= 24 {
		if _, err := tx.ExecContext(ctx, "CREATE TABLE countdown_pending(run_id TEXT PRIMARY KEY NOT NULL) STRICT"); err != nil {
			return err
		}
	}
	if kind == 0x504f5250 && version < 25 && latest >= 25 {
		if _, err := tx.ExecContext(ctx, `ALTER TABLE projects ADD COLUMN initiation_context TEXT NOT NULL DEFAULT '' CHECK(length(initiation_context)<=128);
 DROP INDEX one_initiation;
 CREATE UNIQUE INDEX one_initiation ON projects(profile_id,initiation_context) WHERE initiated=1 AND deleted=0;`); err != nil {
			return err
		}
	}
	if kind == 0x504f5250 && version < 26 && latest >= 26 {
		if _, err := tx.ExecContext(ctx, "CREATE TABLE alert_ack(id TEXT NOT NULL,occurrence TEXT NOT NULL,PRIMARY KEY(id,occurrence)) STRICT"); err != nil {
			return err
		}
	}
	_, err := tx.ExecContext(ctx, fmt.Sprintf("PRAGMA application_id=%d; PRAGMA user_version=%d", kind, latest))
	return err
}

func (s *Store) StartingRegistryVersion() int { return s.startingRegistryVersion }

type Store struct {
	startingRegistryVersion int
	clientTickets           map[string]*clientTicket
	installation            *Store
	client                  *core.ClientNavigation
	previews                []previewEntry
	recoverySchemas         map[int]map[string]string
	preview, rollback       *stagedProfile
	db, reg                 *sql.DB
	root                    string
	lock                    *os.File
}

func (s *Store) Close() error { return errors.Join(s.db.Close(), s.reg.Close(), s.lock.Close()) }

// Open durably reserves the identity before initializing its database. A retry
// resumes that same identity. Missing ready databases require explicit recovery.
func Open(ctx context.Context, dataHome string) (*Store, string, error) {
	return openInstallation(ctx, dataHome, true)
}

// OpenExisting is the service and recovery entry point. Missing or empty
// registry files must never be initialized during ordinary startup.
func OpenExisting(ctx context.Context, dataHome string) (*Store, string, error) {
	return openInstallation(ctx, dataHome, false)
}

func openInstallation(ctx context.Context, dataHome string, allowInit bool) (*Store, string, error) {
	if !filepath.IsAbs(dataHome) {
		return nil, "", errors.New("data home must be absolute")
	}
	if !allowInit {
		info, err := os.Lstat(filepath.Join(dataHome, "portfolio", "registry.sqlite3"))
		if err != nil || !info.Mode().IsRegular() || info.Size() == 0 {
			return nil, "", errors.New("expected initialized registry missing or empty; verify the storage mount")
		}
	}
	if err := os.MkdirAll(dataHome, 0700); err != nil {
		return nil, "", err
	}
	root := filepath.Join(dataHome, "portfolio")
	if err := privateDir(root); err != nil {
		return nil, "", err
	}
	lock, err := os.Open(root)
	if err != nil {
		return nil, "", err
	}
	if err = syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		lock.Close()
		return nil, "", fmt.Errorf("lock installation (another Portfolio instance may be running): %w", err)
	}
	keep := false
	defer func() {
		if !keep {
			lock.Close()
		}
	}()
	profiles := filepath.Join(root, "profiles")
	if err := privateDir(profiles); err != nil {
		return nil, "", err
	}
	reg, err := openDB(filepath.Join(root, "registry.sqlite3"), allowInit)
	if err != nil {
		return nil, "", err
	}
	defer func() {
		if !keep {
			reg.Close()
		}
	}()
	tx, err := reg.BeginTx(ctx, nil)
	if err != nil {
		return nil, "", err
	}
	defer tx.Rollback()
	var startingVersion int
	if err = tx.QueryRowContext(ctx, "PRAGMA user_version").Scan(&startingVersion); err != nil {
		return nil, "", err
	}
	if err = migrate(ctx, tx, 0x504f5252, registrySchema, allowInit); err != nil {
		return nil, "", fmt.Errorf("registry migration failed; verify image compatibility, storage space and permissions: %w", err)
	}
	var id, state string
	err = tx.QueryRowContext(ctx, "SELECT id,state FROM profiles WHERE active=1").Scan(&id, &state)
	if errors.Is(err, sql.ErrNoRows) && !allowInit {
		return nil, "", errors.New("expected active profile missing from registry")
	}
	if errors.Is(err, sql.ErrNoRows) {
		// Orphaned profile directories can indicate a lost registry.
		entries, e := os.ReadDir(profiles)
		if e != nil {
			return nil, "", e
		}
		if len(entries) > 0 {
			return nil, "", errors.New("profiles exist without active registry entry")
		}
		id, state = newID(), "initializing"
		_, err = tx.ExecContext(ctx, "INSERT INTO profiles(id,state,active) VALUES(?,?,1)", id, state)
	}
	if err != nil {
		return nil, "", err
	}
	if !uuid7.MatchString(id) {
		return nil, "", errors.New("invalid registered profile ID")
	}
	if state != "initializing" && state != "ready" {
		return nil, "", errors.New("invalid registered profile state")
	}
	if err = tx.Commit(); err != nil {
		return nil, "", err
	}
	store := &Store{startingRegistryVersion: startingVersion, reg: reg, root: profiles, lock: lock}
	if err = store.replayRestore(ctx, true); err != nil && !errors.Is(err, errReverted) {
		return nil, "", err
	}
	if err = store.cleanRecovery(ctx, true); err != nil {
		return nil, "", err
	}
	pending := state == "initializing"
	db, err := store.profileDB(ctx, id, "Personal", pending)
	if err != nil {
		return nil, "", err
	}
	store.db = db
	if pending {
		if _, err = reg.ExecContext(ctx, "UPDATE profiles SET state='ready' WHERE id=?", id); err != nil {
			db.Close()
			return nil, "", err
		}
	}
	if err = store.recoverChanges(ctx); err != nil {
		db.Close()
		return nil, "", err
	}
	keep = true
	return store, id, nil
}

func initialize(ctx context.Context, db *sql.DB, id, name string, pending bool) error {
	return initializeVersion(ctx, db, id, name, pending, profileVersion)
}
func initializeVersion(ctx context.Context, db *sql.DB, id, name string, pending bool, version int) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err = migrateTo(ctx, tx, 0x504f5250, profileSchema, pending, version); err != nil {
		return err
	}
	var stored string
	err = tx.QueryRowContext(ctx, "SELECT id FROM profile WHERE singleton=1").Scan(&stored)
	if errors.Is(err, sql.ErrNoRows) && pending {
		now := time.Now().UTC().Format(time.RFC3339Nano)
		_, err = tx.ExecContext(ctx, "INSERT INTO profile VALUES(1,?,?,1,?,?)", id, name, now, now)
	} else if err == nil && stored != id {
		return core.ErrOwnership
	}
	if err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) Read(ctx context.Context, id string) (core.Profile, error) {
	return read(ctx, s.db, id)
}
func read(ctx context.Context, db *sql.DB, id string) (core.Profile, error) {
	var p core.Profile
	err := db.QueryRowContext(ctx, "SELECT id,name,revision FROM profile WHERE id=?", id).Scan(&p.ID, &p.Name, &p.Revision)
	if errors.Is(err, sql.ErrNoRows) {
		err = core.ErrOwnership
	}
	return p, err
}
func (s *Store) Rename(ctx context.Context, id, name string, rev int64) (core.Profile, error) {
	var p core.Profile
	err := s.db.QueryRowContext(ctx, "UPDATE profile SET name=?,revision=revision+1,modified_at=? WHERE id=? AND revision=? RETURNING id,name,revision", name, time.Now().UTC().Format(time.RFC3339Nano), id, rev).Scan(&p.ID, &p.Name, &p.Revision)
	if errors.Is(err, sql.ErrNoRows) {
		err = core.ErrConflict
	}
	return p, err
}
