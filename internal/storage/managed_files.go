package storage

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"os"

	"golang.org/x/sys/unix"
	"portfolio/internal/core"
)

// Walk relative to private directory descriptors. Consumer names never become paths.
func managedDir(root, owner string, create bool) (*os.File, error) {
	if !uuid7.MatchString(owner) {
		return nil, core.ErrOwnership
	}
	flags := unix.O_RDONLY | unix.O_DIRECTORY | unix.O_NOFOLLOW | unix.O_CLOEXEC
	fd, err := unix.Open(root, flags, 0)
	if err != nil {
		return nil, err
	}
	for i, part := range []string{owner, "managed", "objects"} {
		if create && i > 0 {
			err = unix.Mkdirat(fd, part, 0700)
			if err == nil {
				err = unix.Fsync(fd)
			}
			if err != nil && !errors.Is(err, unix.EEXIST) {
				unix.Close(fd)
				return nil, err
			}
		}
		next, err := unix.Openat(fd, part, flags, 0)
		unix.Close(fd)
		if err != nil {
			return nil, err
		}
		fd = next
		var st unix.Stat_t
		if err = unix.Fstat(fd, &st); err != nil || st.Mode&0777 != 0700 {
			unix.Close(fd)
			return nil, core.ErrSourceUnavailable
		}
	}
	return os.NewFile(uintptr(fd), "managed objects"), nil
}
func readBytes(dir *os.File, item core.NativeSource) ([]byte, error) {
	if !uuid7.MatchString(item.ID) {
		return nil, core.ErrSourceMissing
	}
	fd, err := unix.Openat(int(dir.Fd()), item.ID, unix.O_RDONLY|unix.O_NOFOLLOW|unix.O_NONBLOCK|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, core.ErrSourceUnavailable
	}
	f := os.NewFile(uintptr(fd), item.ID)
	defer f.Close()
	st, err := f.Stat()
	if err != nil || !st.Mode().IsRegular() || st.Mode().Perm() != 0600 || st.Size() != item.Size || item.Size > 1<<20 {
		return nil, core.ErrSourceUnavailable
	}
	data, err := io.ReadAll(io.LimitReader(f, (1<<20)+1))
	if err != nil || fmt.Sprintf("%x", sha256.Sum256(data)) != item.Hash {
		return nil, core.ErrSourceUnavailable
	}
	return data, nil
}
func (s *Store) ReadManagedFile(ctx context.Context, owner, id string) (core.ManagedFile, error) {
	var out core.ManagedFile
	if err := verifyOwner(ctx, s.db, owner); err != nil {
		return out, err
	}
	item, err := source(ctx, s.db, id)
	if err != nil {
		return out, err
	}
	if item.Kind != "file" {
		return out, core.ErrInvalid
	}
	dir, err := managedDir(s.root, owner, false)
	if err != nil {
		return out, core.ErrSourceUnavailable
	}
	defer dir.Close()
	out.Name = item.Name
	out.Data, err = readBytes(dir, item)
	return out, err
}

// Journal immutable bytes with their identity before touching the filesystem.
// Replay the private staging step on startup after any interrupted import.
func recoverFiles(ctx context.Context, db *sql.DB, root, owner string) error {
	if err := recoverMedia(ctx, db, root, owner); err != nil {
		return err
	}
	rows, err := db.QueryContext(ctx, "SELECT id FROM source_file_jobs")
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
	if err = errors.Join(rows.Err(), rows.Close()); err != nil {
		return err
	}
	for _, id := range ids {
		// A damaged object remains explicitly unavailable. Keep its job for retry
		// without making every other source or the whole profile inaccessible.
		if err = finishFile(ctx, db, root, owner, id); err != nil && !errors.Is(err, core.ErrSourceUnavailable) {
			return err
		}
	}
	return nil
}
func finishFile(ctx context.Context, db *sql.DB, root, owner, id string) error {
	var op string
	var data []byte
	err := db.QueryRowContext(ctx, "SELECT operation,data FROM source_file_jobs WHERE id=?", id).Scan(&op, &data)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	if !uuid7.MatchString(id) {
		return core.ErrSourceUnavailable
	}
	dir, err := managedDir(root, owner, op == "import")
	if err != nil {
		return errors.Join(core.ErrSourceUnavailable, err)
	}
	err = errors.Join(replayFile(ctx, db, dir, id, op, data), dir.Close())
	if err != nil {
		return errors.Join(core.ErrSourceUnavailable, err)
	}
	_, err = db.ExecContext(ctx, "DELETE FROM source_file_jobs WHERE id=?", id)
	return err
}

func replayFile(ctx context.Context, db *sql.DB, dir *os.File, id, op string, data []byte) error {
	fd := int(dir.Fd())
	unlink := func(name string) error {
		err := unix.Unlinkat(fd, name, 0)
		if errors.Is(err, unix.ENOENT) {
			return nil
		}
		return err
	}
	if op == "delete" {
		if err := unlink(id + ".part"); err != nil {
			return err
		}
		if err := unlink(id); err != nil {
			return err
		}
		return dir.Sync()
	}
	item, err := source(ctx, db, id)
	if err != nil {
		return err
	}
	if item.Kind != "file" || int64(len(data)) != item.Size || fmt.Sprintf("%x", sha256.Sum256(data)) != item.Hash {
		return core.ErrSourceUnavailable
	}
	var stat unix.Stat_t
	stage := id + ".part"
	switch err = unix.Fstatat(fd, id, &stat, unix.AT_SYMLINK_NOFOLLOW); {
	case err == nil:
		if _, err = readBytes(dir, item); err != nil {
			return err
		}
	case errors.Is(err, unix.ENOENT):
		if err = unlink(stage); err != nil {
			return err
		}
		staged, err := unix.Openat(fd, stage, unix.O_CREAT|unix.O_EXCL|unix.O_WRONLY|unix.O_CLOEXEC, 0600)
		if err != nil {
			return err
		}
		f := os.NewFile(uintptr(staged), stage)
		_, err = f.Write(data)
		if err == nil {
			err = f.Sync()
		}
		if err = errors.Join(err, f.Close()); err != nil {
			return err
		}
		if err = unix.Linkat(fd, stage, fd, id, 0); err != nil {
			return err
		}
	default:
		return err
	}
	if err = unlink(stage); err != nil {
		return err
	}
	return dir.Sync()
}
