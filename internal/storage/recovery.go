package storage

import (
	"context"
	"database/sql"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"

	"portfolio/internal/core"
)

var errReverted = errors.New("restore failed validation; original installation recovered")

type stagedProfile struct {
	core.RecoveryPreview
	owner, generation string
	rollback          bool
}

func (s *Store) discardPreview() {
	if s.preview != nil && !s.preview.rollback {
		root, err := s.recoveryRoot()
		if err == nil {
			os.RemoveAll(filepath.Join(root, s.preview.generation))
		}
	}
	s.preview = nil
}
func (s *Store) installed(ctx context.Context, id string) (bool, error) {
	var ok bool
	err := s.reg.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM profiles WHERE id=? AND state='ready')", id).Scan(&ok)
	return ok, err
}

type recoveryReaderAt struct {
	context.Context
	io.ReaderAt
}

func (r recoveryReaderAt) ReadAt(p []byte, off int64) (int, error) {
	if err := r.Err(); err != nil {
		return 0, err
	}
	return r.ReaderAt.ReadAt(p, off)
}
func (s *Store) InspectProfile(ctx context.Context, owner string, r io.Reader) (core.RecoveryPreview, error) {
	var p core.RecoveryPreview
	s.discardPreview()
	root, err := s.recoveryRoot()
	if err != nil {
		return p, err
	}
	upload, err := os.CreateTemp(root, "upload-")
	if err != nil {
		return p, err
	}
	defer os.Remove(upload.Name())
	defer upload.Close()
	const maxWire = archiveCapacity + (32 << 20)
	buf := make([]byte, 256<<10)
	var size int64
	for {
		if err = ctx.Err(); err != nil {
			return p, err
		}
		n, er := r.Read(buf)
		if n > 0 {
			size += int64(n)
			if size > maxWire {
				return p, core.ErrCapacity
			}
			if err = spaceFor(root, int64(n)); err != nil {
				return p, err
			}
			if _, err = upload.Write(buf[:n]); err != nil {
				return p, err
			}
		}
		if er == io.EOF {
			break
		}
		if er != nil {
			return p, er
		}
	}
	gen := newID()
	dir := filepath.Join(root, gen)
	if err = os.Mkdir(dir, 0700); err != nil {
		return p, err
	}
	keep := false
	defer func() {
		if !keep {
			os.RemoveAll(dir)
		}
	}()
	inv, total, err := unpack(recoveryReaderAt{ctx, upload}, size, dir)
	if err != nil {
		return p, err
	}
	if _, err = s.verifyGeneration(ctx, dir, inv.ProfileID, inv.Schema, &inv); err != nil {
		return p, err
	}
	installed, err := s.installed(ctx, inv.ProfileID)
	if err != nil {
		return p, err
	}
	p = core.RecoveryPreview{ProfileID: inv.ProfileID, Name: inv.Name, Ticket: newID(), Schema: inv.Schema, Installed: installed, Bytes: total}
	s.preview = &stagedProfile{p, owner, gen, false}
	keep = true
	return p, nil
}
func (s *Store) RollbackInfo(ctx context.Context, owner string) (*core.RecoveryPreview, error) {
	var gen string
	err := s.reg.QueryRowContext(ctx, "SELECT generation FROM rollback_generations WHERE profile_id=?", owner).Scan(&gen)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if !uuid7.MatchString(gen) {
		return nil, core.ErrArchive
	}
	root, err := s.recoveryRoot()
	if err != nil {
		return nil, err
	}
	dir := filepath.Join(root, gen)
	p, err := s.verifyGeneration(ctx, dir, owner, 0, nil)
	if err != nil {
		return nil, err
	}
	var n int64
	err = filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.Type().IsRegular() {
			st, err := d.Info()
			if err != nil {
				return err
			}
			n += st.Size()
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	s.rollback = &stagedProfile{core.RecoveryPreview{Ticket: newID(), ProfileID: owner, Name: p.Name, Schema: profileVersion, Installed: true, Bytes: n}, owner, gen, true}
	return &s.rollback.RecoveryPreview, nil
}
func syncDir(dir string) error {
	f, err := os.Open(dir)
	if err != nil {
		return err
	}
	return errors.Join(f.Sync(), f.Close())
}
func present(dir string) (bool, error) {
	st, err := os.Lstat(dir)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if !st.IsDir() || st.Mode().Perm() != 0700 {
		return false, core.ErrArchive
	}
	return true, nil
}

// Reconcile matching delivered occurrences from the outgoing generation before
// activation. An older snapshot can contain an unclaimed copy of the same alert.
func mergeClaims(ctx context.Context, incoming, previous string) error {
	db, err := openDB(filepath.Join(incoming, databaseMember), false)
	if err != nil {
		return err
	}
	defer db.Close()
	if _, err = db.ExecContext(ctx, "ATTACH DATABASE ? AS previous", filepath.Join(previous, databaseMember)); err != nil {
		return err
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	_, err = tx.ExecContext(ctx, `INSERT OR IGNORE INTO profile_delivery SELECT p.* FROM previous.profile_delivery p JOIN reminders r ON r.id=p.reminder_id;
 UPDATE reminders AS r SET notified=1 WHERE notified=0 AND EXISTS(SELECT 1 FROM profile_delivery d WHERE d.reminder_id=r.id AND d.occurrence=CASE WHEN r.date_only<>'' THEN r.date_only ELSE CAST(r.due AS TEXT) END);
 INSERT OR IGNORE INTO work_delivery SELECT p.* FROM previous.work_delivery p JOIN element_work w ON w.id=p.element_id;
 UPDATE work_schedule AS s SET notified=1 WHERE EXISTS(SELECT 1 FROM work_delivery d WHERE d.element_id=s.element_id AND d.item_id=s.item_id AND d.date=s.date AND d.time=s.time);`)
	if err != nil {
		return err
	}
	var previousVersion int
	if err := tx.QueryRowContext(ctx, "PRAGMA previous.user_version").Scan(&previousVersion); err != nil {
		return err
	}
	if previousVersion >= 26 {
		var incomingVersion int
		if err = tx.QueryRowContext(ctx, "PRAGMA main.user_version").Scan(&incomingVersion); err != nil {
			return err
		}
		if incomingVersion >= 26 {
			if _, err = tx.ExecContext(ctx, "INSERT OR IGNORE INTO alert_ack SELECT * FROM previous.alert_ack"); err != nil {
				return err
			}
		}
	}
	if previousVersion >= 23 {
		if _, err := tx.ExecContext(ctx, "INSERT OR IGNORE INTO countdown_delivery SELECT run_id FROM previous.countdown_delivery"); err != nil {
			return err
		}
	}
	return tx.Commit()
}
func (s *Store) RestoreProfile(ctx context.Context, owner, ticket, name string) error {
	st := s.preview
	if s.rollback != nil && s.rollback.Ticket == ticket {
		st = s.rollback
	}
	if st == nil || st.owner != owner || st.Ticket != ticket || st.Installed && st.Name != name || !st.Installed && name != "" && st.Name != name {
		return core.ErrConflict
	}
	installed, err := s.installed(ctx, st.ProfileID)
	if err != nil {
		return err
	}
	if st.Installed != installed {
		return core.ErrConflict
	}
	root, err := s.recoveryRoot()
	if err != nil {
		return err
	}
	next := filepath.Join(root, st.generation)
	current := filepath.Join(s.root, st.ProfileID)
	actual, err := present(current)
	if err != nil {
		return err
	}
	if actual != installed {
		return core.ErrConflict
	}
	if _, err = s.verifyGeneration(ctx, next, st.ProfileID, 0, nil); err != nil {
		return err
	}
	old := ""
	if installed {
		if _, err = s.verifyGeneration(ctx, current, st.ProfileID, 0, nil, next); err != nil {
			return err
		}
		if err = mergeClaims(ctx, next, current); err != nil {
			return err
		}
		old = newID()
	}
	for _, part := range []string{"managed/objects", "managed"} {
		path := filepath.Join(next, part)
		if exists, e := present(path); e != nil {
			return e
		} else if exists {
			if e = syncDir(path); e != nil {
				return e
			}
		}
	}
	if err = syncDir(next); err != nil {
		return err
	}
	if err = syncDir(root); err != nil {
		return err
	}
	_, err = s.reg.ExecContext(ctx, "INSERT INTO restore_intent VALUES(1,?,?,?)", st.ProfileID, st.generation, old)
	if err != nil {
		return err
	}
	s.preview = nil
	s.rollback = nil
	active := false
	if installed {
		active, err = s.registered(context.WithoutCancel(ctx), st.ProfileID)
		if err != nil {
			return errors.Join(core.ErrRecoveryRestart, err)
		}
	}
	if active {
		if err = s.db.Close(); err != nil {
			return errors.Join(core.ErrRecoveryRestart, err)
		}
	}
	// Once the intent commits, cancellation of the HTTP request cannot interrupt activation.
	durable := context.WithoutCancel(ctx)
	activationErr := s.replayRestore(durable, false)
	if activationErr != nil && !errors.Is(activationErr, errReverted) {
		return errors.Join(core.ErrRecoveryRestart, activationErr)
	}
	if active {
		db, openErr := s.profileDB(durable, st.ProfileID, "", false)
		if openErr != nil {
			return errors.Join(core.ErrRecoveryRestart, activationErr, openErr)
		}
		s.previews = nil
		s.db = db
	}
	if activationErr != nil {
		return activationErr
	}
	// The registry already committed. A housekeeping failure must not let a
	// pre-restore token continue against the restored generation.
	if err = s.cleanRecovery(durable, false); err != nil {
		return errors.Join(core.ErrRecoveryRestart, err)
	}
	return nil
}
func (s *Store) replayRestore(ctx context.Context, resuming bool) error {
	var id, gen, old string
	err := s.reg.QueryRowContext(ctx, "SELECT profile_id,incoming,outgoing FROM restore_intent WHERE singleton=1").Scan(&id, &gen, &old)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	if !uuid7.MatchString(id) || !uuid7.MatchString(gen) || old != "" && !uuid7.MatchString(old) {
		return core.ErrArchive
	}
	root, err := s.recoveryRoot()
	if err != nil {
		return err
	}
	current := filepath.Join(s.root, id)
	incoming := filepath.Join(root, gen)
	if old != "" {
		reserved := filepath.Join(root, old)
		moved, err := present(reserved)
		if err != nil {
			return err
		}
		if !moved {
			if err = os.Rename(current, reserved); err != nil {
				return err
			}
			if err = syncDir(s.root); err != nil {
				return err
			}
			if err = syncDir(root); err != nil {
				return err
			}
		}
	}
	pending, err := present(incoming)
	if err != nil {
		return err
	}
	if pending {
		if exists, err := present(current); err != nil || exists {
			return core.ErrConflict
		}
		if err = os.Rename(incoming, current); err != nil {
			return err
		}
	}
	// Check the switched generation before committing its registry visibility.
	// A power loss may leave either rename already completed.
	if _, verifyErr := s.verifyGeneration(ctx, current, id, 0, nil); verifyErr != nil {
		if old != "" {
			reserved := filepath.Join(root, old)
			if _, e := s.verifyGeneration(ctx, reserved, id, 0, nil); e != nil {
				return errors.Join(verifyErr, e)
			}
		}
		if ok, e := present(current); e != nil {
			return e
		} else if ok {
			if e = os.Rename(current, incoming); e != nil {
				return e
			}
		}
		if old != "" {
			if err = os.Rename(filepath.Join(root, old), current); err != nil {
				return err
			}
		}
		if err = syncDir(root); err != nil {
			return err
		}
		if err = syncDir(s.root); err != nil {
			return err
		}
		tx, e := s.reg.BeginTx(ctx, nil)
		if e != nil {
			return e
		}
		defer tx.Rollback()
		if e = recordRecovery(ctx, tx, id, "reverted"); e != nil {
			return e
		}
		if _, e = tx.ExecContext(ctx, "DELETE FROM restore_intent WHERE singleton=1"); e != nil {
			return e
		}
		if err = tx.Commit(); err != nil {
			return err
		}
		return errReverted
	}
	if err = syncDir(s.root); err != nil {
		return err
	}
	if err = syncDir(root); err != nil {
		return err
	}
	tx, err := s.reg.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, "INSERT INTO profiles(id,state,active) VALUES(?,'ready',0) ON CONFLICT(id) DO NOTHING", id); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, "DELETE FROM profile_changes WHERE id=? AND operation='deleted'", id); err != nil {
		return err
	}
	if old != "" {
		if _, err = tx.ExecContext(ctx, "INSERT INTO rollback_generations VALUES(?,?) ON CONFLICT(profile_id) DO UPDATE SET generation=excluded.generation", id, old); err != nil {
			return err
		}
	}
	// Activation and its fence become visible in the same registry transaction.
	// Rollback also receives a fresh incarnation, even for identical bytes.
	if _, err = tx.ExecContext(ctx, "UPDATE profile_generations SET generation=? WHERE profile_id=?", newID(), id); err != nil {
		return err
	}
	outcome := "restored"
	if resuming {
		outcome = "resumed"
	}
	if err = recordRecovery(ctx, tx, id, outcome); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, "DELETE FROM restore_intent WHERE singleton=1"); err != nil {
		return err
	}
	return tx.Commit()
}

// Startup runs under the installation lock, before a session or scheduler exists.
func (s *Store) cleanRecovery(ctx context.Context, startup bool) error {
	root, err := s.recoveryRoot()
	if err != nil {
		return err
	}
	entries, err := os.ReadDir(root)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		name := entry.Name()
		if uuid7.MatchString(name) {
			var keep bool
			if err = s.reg.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM rollback_generations WHERE generation=?)", name).Scan(&keep); err != nil {
				return err
			}
			if keep || s.retainsClientStage(name) {
				continue
			}
		} else if !startup || !(strings.HasPrefix(name, "upload-") || strings.HasPrefix(name, "export-")) {
			continue
		}
		if err = os.RemoveAll(filepath.Join(root, name)); err != nil {
			return err
		}
	}
	return nil
}

func recordRecovery(ctx context.Context, tx *sql.Tx, id, outcome string) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO recovery_status VALUES(?,?,strftime('%Y-%m-%dT%H:%M:%fZ','now')) ON CONFLICT(profile_id) DO UPDATE SET outcome=excluded.outcome,at=excluded.at`, id, outcome)
	return err
}
func (s *Store) RecoveryStatus(ctx context.Context, id string) (*core.RecoveryStatus, error) {
	var v core.RecoveryStatus
	err := s.reg.QueryRowContext(ctx, "SELECT outcome,at FROM recovery_status WHERE profile_id=?", id).Scan(&v.Outcome, &v.At)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return &v, err
}
