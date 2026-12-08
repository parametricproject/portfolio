package storage

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"errors"
	"fmt"
	"golang.org/x/sys/unix"
	"io"
	"os"
	"portfolio/internal/core"
)

// A generated UUID identifies both the durable intent and its private object.
// No submitted filename participates in filesystem resolution.
func openObject(dir *os.File, id string) (*os.File, error) {
	if !uuid7.MatchString(id) {
		return nil, core.ErrInvalid
	}
	fd, err := unix.Openat(int(dir.Fd()), id, unix.O_NOFOLLOW|unix.O_CLOEXEC|unix.O_RDONLY|unix.O_NONBLOCK, 0)
	if err != nil {
		return nil, err
	}
	return os.NewFile(uintptr(fd), id), nil
}
func verifiedObject(dir *os.File, item core.NativeSource) (*os.File, error) {
	f, err := openObject(dir, item.ID)
	if err != nil {
		return nil, core.ErrSourceUnavailable
	}
	st, err := f.Stat()
	if err != nil || !st.Mode().IsRegular() || st.Mode().Perm() != 0600 || st.Size() != item.Size || item.Size > core.ManagedLimit {
		f.Close()
		return nil, core.ErrSourceUnavailable
	}
	h := sha256.New()
	n, err := io.Copy(h, io.LimitReader(f, item.Size+1))
	if err != nil || n != item.Size || fmt.Sprintf("%x", h.Sum(nil)) != item.Hash {
		f.Close()
		return nil, core.ErrSourceUnavailable
	}
	if _, err = f.Seek(0, 0); err != nil {
		f.Close()
		return nil, err
	}
	return f, nil
}
func (s *Store) OpenMedia(ctx context.Context, owner, id string) (*os.File, core.NativeSource, error) {
	var item core.NativeSource
	if err := verifyOwner(ctx, s.db, owner); err != nil {
		return nil, item, err
	}
	item, err := source(ctx, s.db, id)
	if err != nil {
		return nil, item, err
	}
	if item.Kind != "file" {
		return nil, item, core.ErrInvalid
	}
	dir, err := managedDir(s.root, owner, false)
	if err != nil {
		return nil, item, core.ErrSourceUnavailable
	}
	defer dir.Close()
	f, err := verifiedObject(dir, item)
	return f, item, err
}
func (s *Store) MediaCapacity(ctx context.Context, owner string) (int64, error) {
	if err := verifyOwner(ctx, s.db, owner); err != nil {
		return 0, err
	}
	var n int64
	err := s.db.QueryRowContext(ctx, `SELECT page_count*page_size+(SELECT coalesce(sum(size),0) FROM native_sources WHERE deleted=0 AND kind='file') FROM pragma_page_count(),pragma_page_size()`).Scan(&n)
	return n, err
}
func clearPending(ctx context.Context, db *sql.DB, dir *os.File, id string) error {
	if !uuid7.MatchString(id) {
		return core.ErrInvalid
	}
	if err := unix.Unlinkat(int(dir.Fd()), id+".upload", 0); err != nil && !errors.Is(err, unix.ENOENT) {
		return err
	}
	if err := dir.Sync(); err != nil {
		return err
	}
	_, err := db.ExecContext(ctx, "DELETE FROM media_pending WHERE id=?", id)
	return err
}
func (s *Store) ImportMedia(ctx context.Context, owner, name, parent string, input io.Reader) (core.NativeSource, error) {
	return s.importMedia(ctx, owner, name, parent, input, nil)
}
func (s *Store) importMedia(ctx context.Context, owner, name, parent string, input io.Reader, expected *core.NativeSource) (core.NativeSource, error) {
	var empty core.NativeSource
	if err := verifyOwner(ctx, s.db, owner); err != nil {
		return empty, err
	}
	if err := recoverMedia(ctx, s.db, s.root, owner); err != nil {
		return empty, err
	}
	if !core.ValidFileName(name) {
		return empty, core.ErrInvalid
	}
	if parent != "" {
		folder, err := source(ctx, s.db, parent)
		if err != nil {
			return empty, err
		}
		if folder.Kind != "folder" {
			return empty, core.ErrInvalid
		}
	}
	dir, err := managedDir(s.root, owner, true)
	if err != nil {
		return empty, err
	}
	defer dir.Close()
	if err = spaceFor(s.root, core.ManagedLimit+1<<20); err != nil {
		return empty, err
	}
	id := newID()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return empty, err
	}
	defer tx.Rollback()
	if err = nameAvailable(ctx, tx, core.NativeSource{ID: id, Kind: "file", Name: name, ParentID: parent}); err != nil {
		return empty, err
	}
	if _, err = tx.ExecContext(ctx, "INSERT INTO media_pending(id,name,parent) VALUES(?,?,?)", id, name, parent); err != nil {
		return empty, err
	}
	if err = tx.Commit(); err != nil {
		return empty, err
	}
	fd, err := unix.Openat(int(dir.Fd()), id+".upload", unix.O_CREAT|unix.O_EXCL|unix.O_WRONLY|unix.O_CLOEXEC, 0600)
	if err != nil {
		return empty, err
	}
	f := os.NewFile(uintptr(fd), id)
	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(f, h), io.LimitReader(input, core.ManagedLimit+1))
	if err == nil {
		err = ctx.Err()
	}
	digest := fmt.Sprintf("%x", h.Sum(nil))
	if expected != nil && (expected.Size != n || expected.Hash != digest) {
		err = errors.Join(err, core.ErrSourceUnavailable)
	}
	if n > core.ManagedLimit {
		err = core.ErrCapacity
	}
	if err == nil {
		err = f.Sync()
	}
	err = errors.Join(err, f.Close(), dir.Sync())
	if err != nil {
		return empty, errors.Join(err, clearPending(context.WithoutCancel(ctx), s.db, dir, id))
	}
	if _, err = s.db.ExecContext(ctx, "UPDATE media_pending SET bytes=?,digest=? WHERE id=?", n, digest, id); err != nil {
		// An interrupted statement can have an ambiguous result. Remove staging
		// only when the durable record still describes an incomplete upload.
		durable := context.WithoutCancel(ctx)
		var size int64
		if check := s.db.QueryRowContext(durable, "SELECT bytes FROM media_pending WHERE id=?", id).Scan(&size); check == nil && size < 0 {
			err = errors.Join(err, clearPending(durable, s.db, dir, id))
		}
		return empty, err
	}
	if err = publishMedia(context.WithoutCancel(ctx), s.db, dir, id); err != nil {
		return empty, err
	}
	return source(ctx, s.db, id)
}
func publishMedia(ctx context.Context, db *sql.DB, dir *os.File, id string) error {
	if !uuid7.MatchString(id) {
		return core.ErrInvalid
	}
	var item core.NativeSource
	item.ID = id
	item.Kind = "file"
	if err := db.QueryRowContext(ctx, "SELECT name,parent,bytes,digest FROM media_pending WHERE id=?", id).Scan(&item.Name, &item.ParentID, &item.Size, &item.Hash); err != nil {
		return err
	}
	if item.Size < 0 {
		return clearPending(ctx, db, dir, id)
	}
	fd := int(dir.Fd())
	err := unix.Renameat(fd, id+".upload", fd, id)
	if err != nil && !errors.Is(err, unix.ENOENT) {
		return err
	}
	if err = dir.Sync(); err != nil {
		return err
	}
	obj, err := verifiedObject(dir, item)
	if err != nil {
		return err
	}
	obj.Close()
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, "INSERT INTO native_sources(id,kind,name,parent_id,size,sha256) VALUES(?,'file',?,?,?,?)", id, item.Name, nullable(item.ParentID), item.Size, item.Hash); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, "DELETE FROM media_pending WHERE id=?", id); err != nil {
		return err
	}
	return tx.Commit()
}
func recoverMedia(ctx context.Context, db *sql.DB, root, owner string) error {
	rows, err := db.QueryContext(ctx, "SELECT id FROM media_pending")
	if err != nil {
		return err
	}
	var ids []string
	for rows.Next() {
		var id string
		if err = rows.Scan(&id); err != nil {
			rows.Close()
			return err
		}
		ids = append(ids, id)
	}
	if err = errors.Join(rows.Err(), rows.Close()); err != nil || len(ids) == 0 {
		return err
	}
	dir, err := managedDir(root, owner, true)
	if err != nil {
		return err
	}
	defer dir.Close()
	for _, id := range ids {
		if err = publishMedia(ctx, db, dir, id); err != nil {
			return err
		}
	}
	return nil
}

// Repair only a missing object after the caller verified an identical donor.
func repairObject(dir *os.File, item core.NativeSource, src io.Reader) error {
	fd := int(dir.Fd())
	stage := newID() + ".repair"
	n, err := unix.Openat(fd, stage, unix.O_CREAT|unix.O_EXCL|unix.O_WRONLY|unix.O_CLOEXEC, 0600)
	if err != nil {
		return err
	}
	defer unix.Unlinkat(fd, stage, 0)
	f := os.NewFile(uintptr(n), stage)
	sum := sha256.New()
	size, err := io.Copy(io.MultiWriter(f, sum), io.LimitReader(src, item.Size+1))
	if err == nil && (size != item.Size || fmt.Sprintf("%x", sum.Sum(nil)) != item.Hash) {
		err = core.ErrSourceUnavailable
	}
	if err == nil {
		err = f.Sync()
	}
	if err = errors.Join(err, f.Close()); err != nil {
		return err
	}
	if err = unix.Linkat(fd, stage, fd, item.ID, 0); err != nil {
		return err
	}
	return dir.Sync()
}
