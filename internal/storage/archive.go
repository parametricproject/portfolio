package storage

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
	"modernc.org/sqlite"
	"portfolio/internal/core"
	"portfolio/internal/raster"
)

const archiveCapacity int64 = 4 << 30
const manifestLimit = 8 << 20
const memberLimit = 32768
const objectPrefix = "content/objects/"
const databaseMember = "profile.sqlite3"

type archiveMember struct {
	Size int64  `json:"size"`
	Hash string `json:"sha256"`
}
type inventory struct {
	Format    int                      `json:"format"`
	Schema    int                      `json:"schema"`
	ProfileID string                   `json:"profileId"`
	Name      string                   `json:"name"`
	Files     map[string]archiveMember `json:"files"`
}

func spaceFor(dir string, n int64) error {
	var stat syscall.Statfs_t
	if err := syscall.Statfs(dir, &stat); err != nil {
		return err
	}
	if n < 0 || uint64(n)+(8<<20) > stat.Bavail*uint64(stat.Bsize) {
		return core.ErrSpace
	}
	return nil
}
func (s *Store) recoveryRoot() (string, error) {
	p := filepath.Join(filepath.Dir(s.root), "recovery")
	return p, privateDir(p)
}
func objectMetadata(ctx context.Context, db *sql.DB) (map[string]archiveMember, error) {
	rows, err := db.QueryContext(ctx, "SELECT id,size,sha256 FROM native_sources WHERE kind='file' AND deleted=0")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	files := map[string]archiveMember{}
	for rows.Next() {
		var id string
		var m archiveMember
		if err = rows.Scan(&id, &m.Size, &m.Hash); err != nil {
			return nil, err
		}
		digest, err := hex.DecodeString(m.Hash)
		if !uuid7.MatchString(id) || err != nil || len(digest) != 32 || m.Size < 0 || m.Size > core.ManagedLimit {
			return nil, core.ErrArchive
		}
		if len(files) >= memberLimit-2 {
			return nil, core.ErrCapacity
		}
		files[id] = m
	}
	return files, rows.Err()
}
func writeMember(z *zip.Writer, name string, r io.Reader) (archiveMember, error) {
	h := &zip.FileHeader{Name: name, Method: zip.Store}
	h.SetMode(0600)
	w, err := z.CreateHeader(h)
	if err != nil {
		return archiveMember{}, err
	}
	sum := sha256.New()
	n, err := io.Copy(io.MultiWriter(w, sum), r)
	return archiveMember{n, hex.EncodeToString(sum.Sum(nil))}, err
}

// Stage on the private installation volume. Unlink immediately so process
// exit also releases an interrupted export without a startup sweep.
func (s *Store) StageExport(ctx context.Context, owner string) (*os.File, error) {
	root, err := s.recoveryRoot()
	if err != nil {
		return nil, err
	}
	f, err := os.CreateTemp(root, "export-wire-")
	if err != nil {
		return nil, err
	}
	if err = os.Remove(f.Name()); err == nil {
		err = s.ExportProfile(ctx, owner, f)
	}
	if err == nil {
		_, err = f.Seek(0, io.SeekStart)
	}
	if err != nil {
		f.Close()
		return nil, err
	}
	return f, nil
}

type archiveReader struct {
	ctx    context.Context
	reader io.Reader
}

func (r archiveReader) Read(b []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.reader.Read(b)
}
func (s *Store) ExportProfile(ctx context.Context, owner string, w io.Writer) error {
	p, err := read(ctx, s.db, owner)
	if err != nil {
		return err
	}
	if err = recoverFiles(ctx, s.db, s.root, owner); err != nil {
		return err
	}
	var pending int
	if err = s.db.QueryRowContext(ctx, "SELECT count(*) FROM source_file_jobs").Scan(&pending); err != nil || pending != 0 {
		return core.ErrSourceUnavailable
	}
	root, err := s.recoveryRoot()
	if err != nil {
		return err
	}
	scratch, err := os.MkdirTemp(root, "export-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(scratch)
	objects, err := objectMetadata(ctx, s.db)
	if err != nil {
		return err
	}
	var dbBytes int64
	if err = s.db.QueryRowContext(ctx, "SELECT page_count*page_size FROM pragma_page_count(),pragma_page_size()").Scan(&dbBytes); err != nil {
		return err
	}
	total := dbBytes
	for _, m := range objects {
		total += m.Size
	}
	if total > archiveCapacity {
		return core.ErrCapacity
	}
	if err = spaceFor(root, total+dbBytes+manifestLimit); err != nil {
		return err
	}
	if out, ok := w.(*os.File); ok {
		var fs syscall.Statfs_t
		if err = syscall.Fstatfs(int(out.Fd()), &fs); err != nil {
			return err
		}
		if uint64(total+manifestLimit+(8<<20)) > fs.Bavail*uint64(fs.Bsize) {
			return core.ErrSpace
		}
	}
	if _, err = s.verifyGeneration(ctx, filepath.Join(s.root, owner), owner, profileVersion, nil); err != nil {
		return err
	}
	dbPath := filepath.Join(scratch, databaseMember)
	if _, err = s.db.ExecContext(ctx, "VACUUM INTO ?", dbPath); err != nil {
		return err
	}
	z := zip.NewWriter(w)
	inv := inventory{1, profileVersion, owner, p.Name, map[string]archiveMember{}}
	f, err := os.Open(dbPath)
	if err != nil {
		return err
	}
	member, err := writeMember(z, databaseMember, archiveReader{ctx, f})
	err = errors.Join(err, f.Close())
	if err != nil {
		return err
	}
	inv.Files[databaseMember] = member
	total = member.Size
	if len(objects) > 0 {
		dir, err := managedDir(s.root, owner, false)
		if err != nil {
			return err
		}
		defer dir.Close()
		for id, m := range objects {
			if err = ctx.Err(); err != nil {
				return err
			}
			f, err := verifiedObject(dir, core.NativeSource{ID: id, Size: m.Size, Hash: m.Hash})
			if err != nil {
				return err
			}
			actual, copyErr := writeMember(z, objectPrefix+id, archiveReader{ctx, f})
			if err = errors.Join(copyErr, f.Close()); err != nil || actual != m {
				if err == nil {
					return core.ErrSourceUnavailable
				}
				return err
			}
			inv.Files[objectPrefix+id] = m
			total += m.Size
		}
	}
	data, err := json.Marshal(inv)
	if err != nil {
		return err
	}
	if len(data) > manifestLimit || total+int64(len(data)) > archiveCapacity {
		return core.ErrCapacity
	}
	if _, err = writeMember(z, "manifest.json", bytes.NewReader(data)); err != nil {
		return err
	}
	return z.Close()
}

// Inspect the bounded central directory before archive/zip can allocate file headers.
// The native writer emits single-disk STORE archives with no archive comment.
func checkedZip(f io.ReaderAt, size int64) (*zip.Reader, error) {
	trailer := make([]byte, 22)
	if size < 22 {
		return nil, core.ErrArchive
	}
	if _, err := f.ReadAt(trailer, size-22); err != nil {
		return nil, err
	}
	u16 := binary.LittleEndian.Uint16
	u32 := binary.LittleEndian.Uint32
	u64 := binary.LittleEndian.Uint64
	if u32(trailer) != 0x06054b50 || u32(trailer[4:]) != 0 || u16(trailer[20:]) != 0 || u16(trailer[8:]) != u16(trailer[10:]) {
		return nil, core.ErrArchive
	}
	count := int(u16(trailer[10:]))
	length := int64(u32(trailer[12:]))
	off := int64(u32(trailer[16:]))
	end := size - 22
	// Go may emit a ZIP64 trailer for one large member even when the
	// directory offset and count still fit the classic trailer fields.
	var locator [4]byte
	if end >= 20 {
		if _, err := f.ReadAt(locator[:], end-20); err != nil {
			return nil, err
		}
	}
	if off == 0xffffffff || length == 0xffffffff || count == 65535 || u32(locator[:]) == 0x07064b50 {
		var records [76]byte
		if end < 76 {
			return nil, core.ErrArchive
		}
		if _, err := f.ReadAt(records[:], end-76); err != nil {
			return nil, err
		}
		if u32(records[:]) != 0x06064b50 || u64(records[4:]) != 44 || u32(records[56:]) != 0x07064b50 || u64(records[64:]) != uint64(end-76) || u64(records[32:]) > memberLimit {
			return nil, core.ErrArchive
		}
		if u64(records[16:]) != 0 || u64(records[24:]) != u64(records[32:]) || u32(records[60:]) != 0 || u32(records[72:]) != 1 ||
			(count != 65535 && uint64(count) != u64(records[32:])) || (length != 0xffffffff && uint64(length) != u64(records[40:])) || (off != 0xffffffff && uint64(off) != u64(records[48:])) {
			return nil, core.ErrArchive
		}
		count = int(u64(records[32:]))
		length = int64(u64(records[40:]))
		off = int64(u64(records[48:]))
		end -= 76
	}
	if count < 2 || count > memberLimit || length <= 0 || length > 16<<20 || off < 0 || off != end-length {
		return nil, core.ErrArchive
	}
	cd := make([]byte, length)
	if _, err := f.ReadAt(cd, off); err != nil {
		return nil, err
	}
	for i := 0; i < count; i++ {
		if len(cd) < 46 || u32(cd) != 0x02014b50 {
			return nil, core.ErrArchive
		}
		n := 46 + int(u16(cd[28:])) + int(u16(cd[30:])) + int(u16(cd[32:]))
		if n > len(cd) {
			return nil, core.ErrArchive
		}
		cd = cd[n:]
	}
	if len(cd) != 0 {
		return nil, core.ErrArchive
	}
	z, err := zip.NewReader(f, size)
	if err != nil || len(z.File) != count {
		return nil, core.ErrArchive
	}
	return z, nil
}
func memberData(f *zip.File, w io.Writer) error {
	r, err := f.Open()
	if err != nil {
		return err
	}
	n, err := io.Copy(w, io.LimitReader(r, int64(f.UncompressedSize64)+1))
	err = errors.Join(err, r.Close())
	if err != nil || uint64(n) != f.UncompressedSize64 {
		return core.ErrArchive
	}
	return nil
}
func unpack(f io.ReaderAt, size int64, dir string) (inventory, int64, error) {
	var inv inventory
	z, err := checkedZip(f, size)
	if err != nil {
		return inv, 0, err
	}
	files := map[string]*zip.File{}
	var total int64
	for _, m := range z.File {
		if m.UncompressedSize64 > uint64(archiveCapacity-total) {
			return inv, 0, core.ErrCapacity
		}
		if m.Flags & ^uint16(0x808) != 0 || m.Method != zip.Store || !m.Mode().IsRegular() || m.Mode().Perm()&0111 != 0 || files[m.Name] != nil || m.UncompressedSize64 != m.CompressedSize64 {
			return inv, 0, core.ErrArchive
		}
		if m.Name != "manifest.json" && m.Name != databaseMember && !(strings.HasPrefix(m.Name, objectPrefix) && uuid7.MatchString(strings.TrimPrefix(m.Name, objectPrefix))) {
			return inv, 0, core.ErrArchive
		}
		files[m.Name] = m
		total += int64(m.UncompressedSize64)
	}
	mf := files["manifest.json"]
	if mf == nil || files[databaseMember] == nil || mf.UncompressedSize64 > manifestLimit {
		return inv, 0, core.ErrArchive
	}
	var buf bytes.Buffer
	if err = memberData(mf, &buf); err != nil {
		return inv, 0, err
	}
	if !uniqueManifest(buf.Bytes()) {
		return inv, 0, core.ErrArchive
	}
	dec := json.NewDecoder(&buf)
	dec.DisallowUnknownFields()
	if dec.Decode(&inv) != nil || dec.Decode(new(any)) != io.EOF || inv.Format != 1 || inv.Schema < 15 || inv.Schema > profileVersion || !uuid7.MatchString(inv.ProfileID) || !validTitle(inv.Name) {
		return inv, 0, core.ErrArchive
	}
	delete(files, "manifest.json")
	if len(files) != len(inv.Files) {
		return inv, 0, core.ErrArchive
	}
	if err = spaceFor(dir, total); err != nil {
		return inv, 0, err
	}
	objects := filepath.Join(dir, "managed", "objects")
	if err = os.MkdirAll(objects, 0700); err != nil {
		return inv, 0, err
	}
	for name, m := range files {
		expected, ok := inv.Files[name]
		if !ok || expected.Size != int64(m.UncompressedSize64) {
			return inv, 0, core.ErrArchive
		}
		dest := filepath.Join(dir, databaseMember)
		if name != databaseMember {
			if expected.Size > core.ManagedLimit {
				return inv, 0, core.ErrArchive
			}
			dest = filepath.Join(objects, strings.TrimPrefix(name, objectPrefix))
		}
		out, err := os.OpenFile(dest, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if err != nil {
			return inv, 0, err
		}
		sum := sha256.New()
		err = errors.Join(memberData(m, io.MultiWriter(out, sum)), out.Sync(), out.Close())
		if err != nil || hex.EncodeToString(sum.Sum(nil)) != expected.Hash {
			return inv, 0, core.ErrArchive
		}
	}
	return inv, total, nil
}

type queryer interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}

func schemaObjects(ctx context.Context, db queryer) (map[string]string, error) {
	rows, err := db.QueryContext(ctx, "SELECT name,sql FROM sqlite_schema WHERE sql IS NOT NULL ORDER BY name")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var k, v string
		if err = rows.Scan(&k, &v); err != nil {
			return nil, err
		}
		if len(out) > 300 || len(k) > 256 || len(v) > 65536 {
			return nil, core.ErrArchive
		}
		out[k] = v
	}
	return out, rows.Err()
}

// Derive allowable DDL from the compiled migrations. Recovery can run before
// opening the active profile, including after an interrupted active replacement.
func (s *Store) knownSchema(ctx context.Context, version int) (map[string]string, error) {
	if v := s.recoverySchemas[version]; v != nil {
		return v, nil
	}
	root, err := s.recoveryRoot()
	if err != nil {
		return nil, err
	}
	tmp, err := os.MkdirTemp(root, "export-schema-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(tmp)
	db, err := openDB(filepath.Join(tmp, databaseMember), true)
	if err != nil {
		return nil, err
	}
	defer db.Close()
	if err = initializeVersion(ctx, db, newID(), "Schema", true, version); err != nil {
		return nil, err
	}
	schema, err := schemaObjects(ctx, db)
	if err != nil {
		return nil, err
	}
	if s.recoverySchemas == nil {
		s.recoverySchemas = map[int]map[string]string{}
	}
	s.recoverySchemas[version] = schema
	return schema, nil
}

func (s *Store) verifyGeneration(ctx context.Context, dir, id string, version int, inv *inventory, verifiedDonor ...string) (core.Profile, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	var p core.Profile
	if ok, err := present(dir); err != nil || !ok {
		return p, core.ErrArchive
	}
	db, err := openDB(filepath.Join(dir, databaseMember), false)
	if err != nil {
		return p, err
	}
	defer db.Close()
	conn, err := db.Conn(ctx)
	if err != nil {
		return p, err
	}
	defer conn.Close()
	// Limit untrusted record materialization before inspecting any table or trigger.
	if _, err = sqlite.Limit(conn, 0, 4<<20); err != nil {
		return p, err
	}
	if _, err = conn.ExecContext(ctx, "PRAGMA trusted_schema=OFF"); err != nil {
		return p, err
	}
	var schema, app int
	if err = conn.QueryRowContext(ctx, "PRAGMA user_version").Scan(&schema); err != nil || schema < 15 || schema > profileVersion || version != 0 && schema != version {
		return p, core.ErrArchive
	}
	version = schema
	if err = conn.QueryRowContext(ctx, "PRAGMA application_id").Scan(&app); err != nil || app != 0x504f5250 {
		return p, core.ErrArchive
	}
	expected, err := s.knownSchema(ctx, version)
	if err != nil {
		return p, err
	}
	actual, err := schemaObjects(ctx, conn)
	if err != nil || !maps.Equal(actual, expected) {
		return p, core.ErrArchive
	}
	var integrity string
	var violations, jobs int
	if err = conn.QueryRowContext(ctx, "PRAGMA integrity_check(1)").Scan(&integrity); err != nil || integrity != "ok" {
		return p, core.ErrArchive
	}
	if err = conn.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM pragma_foreign_key_check),EXISTS(SELECT 1 FROM source_file_jobs)").Scan(&violations, &jobs); err != nil || violations != 0 || jobs != 0 {
		return p, core.ErrArchive
	}
	var invalid bool
	if err = conn.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM focus_elements e LEFT JOIN element_text t ON t.id=e.id LEFT JOIN element_work w ON w.id=e.id WHERE (e.type='wb08.text')<>(t.id IS NOT NULL) OR (e.type<>'wb08.text')<>(w.id IS NOT NULL) OR e.type NOT IN ('wb08.text','wb07.milestone','wb09.list','wb01.kanban','wb03.table','wb04.draw','wb06.image','wb05.spreadsheet','wb02.chart'))`).Scan(&invalid); err != nil || invalid {
		return p, core.ErrArchive
	}
	if version >= 21 {
		if err := validateRegistryArchive(ctx, conn, version); err != nil {
			return p, err
		}
	}
	if version >= 20 {
		if err = validateCalculationArchive(ctx, conn); err != nil {
			return p, err
		}
	}
	if version >= 19 {
		if err = validateArchivedInk(ctx, conn); err != nil {
			return p, err
		}
	}
	if version >= 18 {
		var pending int
		if err = conn.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM media_pending)").Scan(&pending); err != nil || pending != 0 {
			return p, core.ErrArchive
		}
		if err = validateStoredVisuals(ctx, conn); err != nil {
			return p, err
		}
	}
	if err = validateArchiveReferences(ctx, conn, version); err != nil {
		return p, err
	}
	conn.Close()
	p, err = read(ctx, db, id)
	if err != nil || !validTitle(p.Name) || inv != nil && p.Name != inv.Name {
		return p, core.ErrArchive
	}
	files, err := objectMetadata(ctx, db)
	if err != nil {
		return p, err
	}
	if inv != nil && len(files)+1 != len(inv.Files) {
		return p, core.ErrArchive
	}
	if len(files) > 0 {
		objects, err := managedDir(filepath.Dir(dir), filepath.Base(dir), len(verifiedDonor) == 1)
		if err != nil {
			return p, err
		}
		defer objects.Close()
		images := map[string]bool{}
		if inv != nil && version >= 18 {
			rows, e := db.QueryContext(ctx, `SELECT DISTINCT r.source_id FROM element_references r JOIN focus_elements e ON e.id=r.element_id JOIN native_sources s ON s.id=r.source_id WHERE e.type='wb06.image' AND s.deleted=0`)
			if e != nil {
				return p, e
			}
			for rows.Next() {
				var key string
				if e = rows.Scan(&key); e != nil {
					rows.Close()
					return p, e
				}
				images[key] = true
			}
			if e = errors.Join(rows.Err(), rows.Close()); e != nil {
				return p, e
			}
		}
		for key, m := range files {
			if err = ctx.Err(); err != nil {
				return p, err
			}
			if inv != nil && inv.Files[objectPrefix+key] != m {
				return p, core.ErrArchive
			}
			item := core.NativeSource{ID: key, Size: m.Size, Hash: m.Hash}
			if object, e := verifiedObject(objects, item); e == nil {
				if images[key] {
					_, e = raster.Decode(ctx, object)
					if e != nil {
						object.Close()
						return p, core.ErrArchive
					}
				}
				object.Close()
				continue
			}
			// Only a confirmed replacement can heal an absent byte object. Reuse
			// the native immutable import path and require the outgoing digest.
			var stat unix.Stat_t
			if len(verifiedDonor) != 1 || !errors.Is(unix.Fstatat(int(objects.Fd()), key, &stat, unix.AT_SYMLINK_NOFOLLOW), unix.ENOENT) {
				return p, core.ErrArchive
			}
			donor := verifiedDonor[0]
			sourceDir, e := managedDir(filepath.Dir(donor), filepath.Base(donor), false)
			if e != nil {
				return p, core.ErrArchive
			}
			f, e := verifiedObject(sourceDir, item)
			sourceDir.Close()
			if e != nil {
				return p, core.ErrArchive
			}
			e = repairObject(objects, item, f)
			f.Close()
			if e != nil {
				return p, e
			}
		}
	}
	if version < profileVersion {
		err = initialize(ctx, db, id, p.Name, false)
	}
	return p, err
}

// The on-disk reference index governs managed-file deletion. Validate both
// directions before allowing restored content to participate in that lifecycle.
func validateArchiveReferences(ctx context.Context, conn *sql.Conn, version int) error {
	const expected = `WITH expected(element_id,source_id) AS (
 SELECT t.id,json_extract(s.value,'$.reference') FROM element_text t,json_each(t.spans) s WHERE coalesce(json_extract(s.value,'$.reference'),'')<>''
 UNION SELECT w.id,json_extract(w.payload,'$.sourceId') FROM element_work w JOIN focus_elements e ON w.id=e.id WHERE e.type='wb06.image'
 UNION SELECT w.id,r.value FROM element_work w,json_each(w.payload,'$.references') r
 UNION SELECT w.id,r.value FROM element_work w,json_each(w.payload,'$.items') i,json_each(i.value,'$.references') r
 UNION SELECT w.id,r.value FROM element_work w,json_each(w.payload,'$.cards') i,json_each(i.value,'$.references') r
 UNION SELECT w.id,json_extract(c.value,'$.attributeId') FROM element_work w,json_each(w.payload,'$.columns') c WHERE json_extract(c.value,'$.type')='projection'
 UNION SELECT w.id,v.value FROM element_work w,json_each(w.payload,'$.columns') c,json_each(w.payload,'$.rows') r,json_each(r.value,'$.cells') v WHERE json_extract(c.value,'$.type') IN ('file','entity') AND json_extract(c.value,'$.id')=v.key)
 SELECT EXISTS(SELECT * FROM expected EXCEPT SELECT * FROM element_references) OR EXISTS(SELECT * FROM element_references EXCEPT SELECT * FROM expected)`
	var invalid bool
	if err := conn.QueryRowContext(ctx, expected).Scan(&invalid); err != nil || invalid {
		return core.ErrArchive
	}
	if version >= 16 {
		err := conn.QueryRowContext(ctx, `WITH expected(id,element_id) AS (
 SELECT json_extract(c.value,'$.id'),w.id FROM element_work w,json_each(w.payload,'$.cards') c WHERE c.type='object'
 UNION ALL SELECT json_extract(c.value,'$.id'),w.id FROM element_work w,json_each(w.payload,'$.columns') c WHERE c.type='object' AND EXISTS(SELECT 1 FROM focus_elements e WHERE e.id=w.id AND e.type='wb03.table')
 UNION ALL SELECT json_extract(c.value,'$.id'),w.id FROM element_work w,json_each(w.payload,'$.rows') c WHERE c.type='object' AND EXISTS(SELECT 1 FROM focus_elements e WHERE e.id=w.id AND e.type='wb03.table'))
 SELECT EXISTS(SELECT * FROM expected EXCEPT SELECT * FROM structured_children) OR EXISTS(SELECT * FROM structured_children EXCEPT SELECT * FROM expected) OR (SELECT count(*) FROM expected)<>(SELECT count(*) FROM structured_children)`).Scan(&invalid)
		if err != nil || invalid {
			return core.ErrArchive
		}
	}
	return nil
}

// Refuse ambiguous manifest keys (encoding/json otherwise accepts the last
// occurrence). This format contains objects and scalars, never nested arrays.
func uniqueManifest(data []byte) bool {
	d := json.NewDecoder(bytes.NewReader(data))
	d.UseNumber()
	var read func(int) bool
	read = func(depth int) bool {
		if depth > 4 {
			return false
		}
		v, err := d.Token()
		if err != nil {
			return false
		}
		delim, container := v.(json.Delim)
		if !container {
			return depth > 0
		}
		if delim != '{' {
			return false
		}
		seen := map[string]bool{}
		for d.More() {
			token, err := d.Token()
			key, ok := token.(string)
			if err != nil || !ok || len(key) > 256 || len(seen) >= memberLimit || seen[key] {
				return false
			}
			seen[key] = true
			if !read(depth + 1) {
				return false
			}
		}
		v, err = d.Token()
		return err == nil && v == json.Delim('}')
	}
	return read(0)
}

func (m *archiveMember) UnmarshalJSON(data []byte) error {
	var raw struct {
		Size *int64 `json:"size"`
		Hash string `json:"sha256"`
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&raw) != nil || raw.Size == nil || *raw.Size < 0 || *raw.Size > archiveCapacity {
		return core.ErrArchive
	}
	digest, err := hex.DecodeString(raw.Hash)
	if err != nil || len(digest) != sha256.Size {
		return core.ErrArchive
	}
	*m = archiveMember{Size: *raw.Size, Hash: raw.Hash}
	return nil
}
