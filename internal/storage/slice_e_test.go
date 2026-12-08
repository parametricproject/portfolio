package storage

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"portfolio/internal/core"
)

func TestStructuredRoundTrip(t *testing.T) {
	ctx := context.Background()
	home := t.TempDir()
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	s, owner, err := Open(ctx, home)
	check(err)
	menu := core.NewMenu(owner, s)
	p, err := menu.CreateProject(ctx, "Mixed composition")
	check(err)
	snap, err := menu.Projects(ctx)
	check(err)
	scope := core.FocusScope{ProjectID: p.ID, WorkspaceID: snap.Workspaces.Selected, WorkspaceRevision: snap.Workspaces.Revision, EnvironmentRevision: snap.Environment.Revision}
	receipt, err := menu.CreateFocus(ctx, scope, core.FocusCreation{RequestID: testRequestID, Revision: 1, Body: "Keep this"})
	check(err)
	d, err := menu.FocusDetail(ctx, scope, receipt.FocusID)
	check(err)
	create := func(kind string) {
		t.Helper()
		d, err = menu.ChangeElements(ctx, scope, core.ElementChange{FocusID: d.Focus.ID, Revision: d.Focus.Revision, Action: "create", Type: kind})
		check(err)
	}
	for _, kind := range []string{core.KanbanType, core.KanbanType, core.TableType, core.MilestoneType, core.ListType} {
		create(kind)
	}
	src := func(cmd core.SourceCommand) core.NativeSource {
		t.Helper()
		ss, err := menu.ChangeSource(ctx, cmd)
		check(err)
		for _, r := range ss {
			if r.Name == cmd.Name {
				return r
			}
		}
		t.Fatal("source missing")
		return core.NativeSource{}
	}
	domain := src(core.SourceCommand{Action: "domain", Name: "Samples"})
	entity := src(core.SourceCommand{Action: "entity", Name: "Record", Domain: domain.ID})
	file := src(core.SourceCommand{Action: "import", Name: "image.dat", Data: []byte{1, 3, 5}})
	schema := src(core.SourceCommand{Action: "schema", ParentID: domain.ID, Name: "Count", ValueType: "integer"})
	countValue := "5"
	_ = src(core.SourceCommand{Action: "attribute", ParentID: entity.ID, SchemaID: schema.ID, Value: &countValue, Name: schema.Name})
	write := func(i int, w *core.StructuredContent, convert ...string) error {
		el := d.Elements[i]
		updated, e := menu.SaveStructured(ctx, scope, core.StructuredChange{FocusID: d.Focus.ID, ElementID: el.ID, ContentRevision: el.ContentRevision, Structured: w, ConvertedColumns: convert})
		if e == nil {
			d = updated
		}
		return e
	}
	card := core.Card{ID: newID(), Title: "Test", Body: "literal text", References: []string{entity.ID, file.ID}}
	check(write(1, &core.StructuredContent{Title: "A", Cards: []core.Card{card}}))
	a, b := d.Elements[1], d.Elements[2]
	move := core.CardTransfer{FocusID: d.Focus.ID, SourceID: a.ID, SourceRevision: a.ContentRevision, DestinationID: b.ID, DestinationRevision: b.ContentRevision, CardID: card.ID}
	foreign := scope
	foreign.ProjectID = newID()
	if _, err = menu.TransferCard(ctx, foreign, move); err == nil {
		t.Fatal("cross owner transfer")
	}
	stale := move
	stale.DestinationRevision++
	if _, err = menu.TransferCard(ctx, scope, stale); !errors.Is(err, core.ErrConflict) {
		t.Fatal(err)
	}
	// Reject the destination write after the source payload and reference index
	// have been rewritten. Both columns must return to their original revisions.
	_, err = s.db.Exec("CREATE TEMP TRIGGER refuse_transfer BEFORE UPDATE ON element_work WHEN OLD.id='" + b.ID + "' BEGIN SELECT RAISE(ABORT,'transfer test'); END")
	check(err)
	if _, err = menu.TransferCard(ctx, scope, move); err == nil {
		t.Fatal("expected destination write failure")
	}
	recovered, err := menu.FocusDetail(ctx, scope, receipt.FocusID)
	check(err)
	if !reflect.DeepEqual(recovered, d) {
		t.Fatal("partial transfer survived rollback")
	}
	_, err = s.db.Exec("DROP TRIGGER refuse_transfer")
	check(err)
	d, err = menu.TransferCard(ctx, scope, move)
	check(err)
	if _, err = menu.TransferCard(ctx, scope, move); !errors.Is(err, core.ErrConflict) {
		t.Fatal("ambiguous replay", err)
	}
	if len(d.Elements[1].Structured.Cards) != 0 || !reflect.DeepEqual(d.Elements[2].Structured.Cards[0], card) {
		t.Fatal("lost or copied card")
	}
	colID, entityCol, projection := newID(), newID(), newID()
	tbl := &core.StructuredContent{Title: "Measurements", Columns: []core.TableColumn{{ID: colID, Name: "Measure", Type: "text"}, {ID: entityCol, Name: "Person", Type: "entity"}, {ID: projection, Name: "Count", Type: "projection", EntityColumnID: entityCol, AttributeID: schema.ID}}, Rows: []core.TableRow{{ID: newID(), Name: "Reference sample", Cells: map[string]string{colID: "9007199254740993", entityCol: entity.ID}}}, Sort: &core.TableSort{ColumnID: colID, Descending: true}, Filter: &core.TableFilter{ColumnID: colID, Text: "9"}}
	check(write(3, tbl))
	tbl.Columns[0].Type = "integer"
	if write(3, tbl) == nil {
		t.Fatal("implicit conversion")
	}
	incompatible := *tbl
	incompatible.Columns = append([]core.TableColumn(nil), tbl.Columns...)
	incompatible.Columns[0].Type = "date"
	if write(3, &incompatible, colID) == nil {
		t.Fatal("incompatible conversion")
	}
	unchanged, err := menu.FocusDetail(ctx, scope, receipt.FocusID)
	check(err)
	if !reflect.DeepEqual(d, unchanged) {
		t.Fatal("conversion changed stored data on failure")
	}
	check(write(3, tbl, colID))
	tbl.Rows[0].Cells[projection] = "forged"
	if write(3, tbl) == nil {
		t.Fatal("writable projection")
	}
	delete(tbl.Rows[0].Cells, projection)
	// Shared Tasks must retain source identities and remap only owned children.
	colElement, tabElement := d.Elements[2].ID, d.Elements[3].ID
	task := func(in core.ElementChange) {
		t.Helper()
		in.FocusID = d.Focus.ID
		in.Revision = d.Focus.Revision
		d, err = menu.ChangeElements(ctx, scope, in)
		check(err)
	}
	task(core.ElementChange{Action: "group", IDs: []string{colElement, tabElement}})
	task(core.ElementChange{Action: "duplicate", IDs: []string{colElement}})
	copyCard := d.Elements[len(d.Elements)-2].Structured.Cards[0]
	copyTable := d.Elements[len(d.Elements)-1].Structured
	if copyCard.ID == card.ID || !reflect.DeepEqual(copyCard.References, card.References) || copyTable.Columns[0].ID == colID || copyTable.Rows[0].Name != "Reference sample" || copyTable.Rows[0].ID == tbl.Rows[0].ID || copyTable.Rows[0].Cells[copyTable.Columns[0].ID] != "9007199254740993" || copyTable.Sort.ColumnID != copyTable.Columns[0].ID || copyTable.Columns[2].EntityColumnID != copyTable.Columns[1].ID {
		t.Fatal("duplicate lost identity mapping")
	}
	task(core.ElementChange{Action: "lock", IDs: []string{colElement}})
	move.SourceID, move.DestinationID = colElement, d.Elements[1].ID
	move.SourceRevision, move.DestinationRevision = d.Elements[2].ContentRevision, d.Elements[1].ContentRevision
	if _, err = menu.TransferCard(ctx, scope, move); !errors.Is(err, core.ErrFocus) {
		t.Fatal("locked transfer", err)
	}
	task(core.ElementChange{Action: "unlock", IDs: []string{colElement}})
	task(core.ElementChange{Action: "move", IDs: []string{colElement}, DX: 11, DY: 7})
	empty, err := menu.CreateFocus(ctx, scope, core.FocusCreation{RequestID: "41863367-0df3-42b2-b684-4cef792331bb", Revision: d.Revision, InitialType: "empty"})
	check(err)
	before, err := menu.FocusDetail(ctx, scope, receipt.FocusID)
	check(err)
	var archive bytes.Buffer
	check(menu.ExportProfile(ctx, &archive))
	// Reopen on a different installation with an independently active profile.
	check(s.Close())
	dest := t.TempDir()
	s, other, err := Open(ctx, dest)
	check(err)
	menu = core.NewMenu(other, s)
	preview, err := menu.InspectProfile(ctx, bytes.NewReader(archive.Bytes()))
	check(err)
	if preview.Installed || preview.ProfileID != owner {
		t.Fatal(preview)
	}
	check(menu.RestoreProfile(ctx, preview.Ticket, ""))
	_, err = s.Switch(ctx, owner)
	check(err)
	check(s.Close())
	s, id, err := Open(ctx, dest)
	check(err)
	defer s.Close()
	if id != owner {
		t.Fatal(id)
	}
	got, err := s.FocusDetail(ctx, owner, scope, receipt.FocusID)
	check(err)
	if !reflect.DeepEqual(got, before) {
		t.Fatal("mixed composition did not round trip")
	}
	emptyDetail, err := s.FocusDetail(ctx, owner, scope, empty.FocusID)
	check(err)
	historical, err := s.Receipt(ctx, owner, scope, testRequestID)
	check(err)
	if len(emptyDetail.Elements) != 0 || emptyDetail.Focus.ID != empty.FocusID || historical != receipt {
		t.Fatal("empty Focus or historical receipt lost")
	}
	mf, err := s.ReadManagedFile(ctx, owner, file.ID)
	check(err)
	if !bytes.Equal(mf.Data, []byte{1, 3, 5}) {
		t.Fatal("file mismatch")
	}
	if _, err = s.ReadManagedFile(ctx, other, file.ID); err == nil {
		t.Fatal("foreign file read")
	}
}

func TestReplacementAndRollback(t *testing.T) {
	ctx := context.Background()
	home := t.TempDir()
	s, id, err := Open(ctx, home)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { s.Close() }()
	generation := func() string {
		t.Helper()
		g, e := s.Generation(ctx, id)
		if e != nil || g == "" {
			t.Fatal(g, e)
		}
		return g
	}
	original := generation()
	var buf bytes.Buffer
	if err = s.ExportProfile(ctx, id, &buf); err != nil {
		t.Fatal(err)
	}
	p, err := s.Read(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	_, err = s.Rename(ctx, id, "Newer", p.Revision)
	if err != nil {
		t.Fatal(err)
	}
	preview, err := s.InspectProfile(ctx, id, bytes.NewReader(buf.Bytes()))
	if err != nil {
		t.Fatal(err)
	}
	if err = s.RestoreProfile(ctx, id, preview.Ticket, "wrong"); !errors.Is(err, core.ErrConflict) {
		t.Fatal(err)
	}
	if err = s.RestoreProfile(ctx, id, preview.Ticket, preview.Name); err != nil {
		t.Fatal(err)
	}
	check := func(want string) {
		t.Helper()
		p, e := s.Read(ctx, id)
		if e != nil || p.Name != want {
			t.Fatal(p, e)
		}
	}
	check("Personal")
	restored := generation()
	if original == restored {
		t.Fatal("replacement reused generation")
	}
	s.Close()
	s, _, err = Open(ctx, home)
	if err != nil {
		t.Fatal(err)
	}
	if generation() != restored {
		t.Fatal("restart changed generation")
	}
	rollback, err := s.RollbackInfo(ctx, id)
	if err != nil || rollback.Name != "Newer" {
		t.Fatal(rollback, err)
	}
	// Simulate power loss after moving out the installed generation, before moving in the retained generation.
	st := s.rollback
	nextOld := newID()
	_, err = s.reg.Exec("INSERT INTO restore_intent VALUES(1,?,?,?)", id, st.generation, nextOld)
	if err != nil {
		t.Fatal(err)
	}
	root, err := s.recoveryRoot()
	if err != nil {
		t.Fatal(err)
	}
	s.Close()
	if err = os.Rename(filepath.Join(s.root, id), filepath.Join(root, nextOld)); err != nil {
		t.Fatal(err)
	}
	s, _, err = Open(ctx, home)
	if err != nil {
		t.Fatal(err)
	}
	check("Newer")
	replayed := generation()
	if replayed == restored || replayed == original {
		t.Fatal("replay reused generation")
	}
	rollback, err = s.RollbackInfo(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if err = s.RestoreProfile(ctx, id, rollback.Ticket, rollback.Name); err != nil {
		t.Fatal(err)
	}
	check("Personal")
	if g := generation(); g == restored || g == original || g == replayed {
		t.Fatal("rollback reused generation")
	}
}
func TestRejectUnsafeRecovery(t *testing.T) {
	ctx := context.Background()
	s, id, err := Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	for _, names := range [][]string{{"manifest.json", "../outside"}, {"manifest.json", "manifest.json"}, {databaseMember, "manifest.json", "extra.exe"}} {
		var buf bytes.Buffer
		z := zip.NewWriter(&buf)
		for _, n := range names {
			w, e := z.CreateHeader(&zip.FileHeader{Name: n, Method: zip.Store})
			if e != nil {
				t.Fatal(e)
			}
			json.NewEncoder(w).Encode(map[string]string{"invalid": "true"})
		}
		z.Close()
		if _, err = s.InspectProfile(ctx, id, &buf); err == nil {
			t.Fatal("accepted", names)
		}
	}
	if err = spaceFor(s.root, 1<<62); !errors.Is(err, core.ErrSpace) {
		t.Fatal(err)
	}
	if _, err = s.Read(ctx, id); err != nil {
		t.Fatal(err)
	}
}

func TestStructuredMigrationRetry(t *testing.T) {
	ctx := context.Background()
	s, id, err := Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	_, err = s.db.Exec(dropWorkspaceInkForLegacyFixture + `DROP TABLE media_pending;DROP TABLE profile_delivery;DROP TABLE structured_children;DELETE FROM element_types WHERE type IN('wb01.kanban','wb03.table','wb04.draw','wb06.image');PRAGMA user_version=15;CREATE TABLE profile_delivery(collision INTEGER);`)
	if err != nil {
		t.Fatal(err)
	}
	if initialize(ctx, s.db, id, "", false) == nil {
		t.Fatal("upgrade collision accepted")
	}
	var version, count int
	if err = s.db.QueryRow("SELECT user_version,(SELECT count(*) FROM element_types) FROM pragma_user_version").Scan(&version, &count); err != nil || version != 15 || count != 3 {
		t.Fatal(version, count, err)
	}
	if _, err = s.db.Exec("DROP TABLE profile_delivery"); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if err = initialize(ctx, s.db, id, "", false); err != nil {
			t.Fatal(err)
		}
	}
}

func TestArchiveCapacityAndHashValidation(t *testing.T) {
	ctx := context.Background()
	s, id, err := Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	var buf bytes.Buffer
	if err = s.ExportProfile(ctx, id, &buf); err != nil {
		t.Fatal(err)
	}
	// Modify a payload but recalculate ZIP CRCs. The manifest must independently detect it.
	zr, err := zip.NewReader(bytes.NewReader(buf.Bytes()), int64(buf.Len()))
	if err != nil {
		t.Fatal(err)
	}
	var altered bytes.Buffer
	out := zip.NewWriter(&altered)
	for _, m := range zr.File {
		r, e := m.Open()
		if e != nil {
			t.Fatal(e)
		}
		data, e := io.ReadAll(r)
		r.Close()
		if e != nil {
			t.Fatal(e)
		}
		if m.Name == databaseMember {
			data[len(data)-1] ^= 1
		}
		if _, e = writeMember(out, m.Name, bytes.NewReader(data)); e != nil {
			t.Fatal(e)
		}
	}
	if err = out.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err = s.InspectProfile(ctx, id, &altered); !errors.Is(err, core.ErrArchive) {
		t.Fatal(err)
	}
	var oversized bytes.Buffer
	out = zip.NewWriter(&oversized)
	hdr := &zip.FileHeader{Name: databaseMember, Method: zip.Store, UncompressedSize64: uint64(archiveCapacity) + 1, CompressedSize64: uint64(archiveCapacity) + 1}
	hdr.SetMode(0600)
	if _, err = out.CreateRaw(hdr); err != nil {
		t.Fatal(err)
	}
	writeMember(out, "manifest.json", bytes.NewReader([]byte("{}")))
	out.Close()
	if _, err = s.InspectProfile(ctx, id, &oversized); !errors.Is(err, core.ErrCapacity) {
		t.Fatalf("oversized declaration: %v", err)
	}
	// Preflight a large logical profile without creating large objects on disk.
	if _, err = s.db.Exec(`WITH RECURSIVE n(v) AS (VALUES(0) UNION ALL SELECT v+1 FROM n WHERE v<4096)
 INSERT INTO native_sources(id,kind,name,size,sha256) SELECT printf('00000000-0000-7000-8000-%012x',v),'file',printf('file%d',v),1048576,lower(hex(zeroblob(32))) FROM n`); err != nil {
		t.Fatal(err)
	}
	if err = s.ExportProfile(ctx, id, io.Discard); !errors.Is(err, core.ErrCapacity) {
		t.Fatal(err)
	}
}

func TestRestoreKeepsClaimAfterCompletion(t *testing.T) {
	ctx := context.Background()
	s, id, err := Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	m := core.NewMenu(id, s)
	due := int64(1700000000)
	if err = m.ChangeReminder(ctx, core.ReminderChange{Action: "create", Title: "Due", Due: &due}); err != nil {
		t.Fatal(err)
	}
	var b bytes.Buffer
	if err = m.ExportProfile(ctx, &b); err != nil {
		t.Fatal(err)
	}
	n, err := s.NotifyDue(ctx, id, due)
	if err != nil || n != 1 {
		t.Fatal(n, err)
	}
	reminders, err := s.ListReminders(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if err = m.ChangeReminder(ctx, core.ReminderChange{Action: "complete", ID: reminders[0].ID, Revision: reminders[0].Revision}); err != nil {
		t.Fatal(err)
	}
	p, err := m.InspectProfile(ctx, &b)
	if err != nil {
		t.Fatal(err)
	}
	if err = m.RestoreProfile(ctx, p.Ticket, p.Name); err != nil {
		t.Fatal(err)
	}
	n, err = s.NotifyDue(ctx, id, due+1)
	if err != nil || n != 0 {
		t.Fatal("redelivered", n, err)
	}
}

func TestDamagedIncomingGenerationRevertsAtStartup(t *testing.T) {
	ctx := context.Background()
	home := t.TempDir()
	s, id, err := Open(ctx, home)
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	if err = s.ExportProfile(ctx, id, &buf); err != nil {
		t.Fatal(err)
	}
	if _, err = s.InspectProfile(ctx, id, &buf); err != nil {
		t.Fatal(err)
	}
	root, err := s.recoveryRoot()
	if err != nil {
		t.Fatal(err)
	}
	if err = os.Truncate(filepath.Join(root, s.preview.generation, databaseMember), 0); err != nil {
		t.Fatal(err)
	}
	_, err = s.reg.Exec("INSERT INTO restore_intent VALUES(1,?,?,?)", id, s.preview.generation, newID())
	if err != nil {
		t.Fatal(err)
	}
	s.Close()
	s, _, err = Open(ctx, home)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	p, err := s.Read(ctx, id)
	if err != nil || p.Name != "Personal" {
		t.Fatal(p, err)
	}
	v, err := s.RecoveryStatus(ctx, id)
	if err != nil || v == nil || v.Outcome != "reverted" {
		t.Fatal(v, err)
	}
}

func TestArchiveSchemaCompatibility(t *testing.T) {
	ctx := context.Background()
	s, id, err := Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	build := func(version int, extra string) []byte {
		t.Helper()
		path := filepath.Join(t.TempDir(), databaseMember)
		db, err := openDB(path, true)
		if err != nil {
			t.Fatal(err)
		}
		if err = initializeVersion(ctx, db, id, "Personal", true, min(version, profileVersion)); err != nil {
			t.Fatal(err)
		}
		if extra != "" {
			if _, err = db.Exec(extra); err != nil {
				t.Fatal(err)
			}
		}
		if err = db.Close(); err != nil {
			t.Fatal(err)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		var b bytes.Buffer
		z := zip.NewWriter(&b)
		m, err := writeMember(z, databaseMember, bytes.NewReader(data))
		if err != nil {
			t.Fatal(err)
		}
		raw, err := json.Marshal(inventory{Format: 1, Schema: version, ProfileID: id, Name: "Personal", Files: map[string]archiveMember{databaseMember: m}})
		if err != nil {
			t.Fatal(err)
		}
		if _, err = writeMember(z, "manifest.json", bytes.NewReader(raw)); err != nil {
			t.Fatal(err)
		}
		if err = z.Close(); err != nil {
			t.Fatal(err)
		}
		return b.Bytes()
	}
	for _, bad := range [][]byte{build(profileVersion+1, ""), build(16, "CREATE VIEW extra AS SELECT name FROM profile")} {
		if _, err = s.InspectProfile(ctx, id, bytes.NewReader(bad)); !errors.Is(err, core.ErrArchive) {
			t.Fatal("unsupported schema accepted", err)
		}
	}
	for sourceVersion := 15; sourceVersion <= profileVersion; sourceVersion++ {
		p, err := s.InspectProfile(ctx, id, bytes.NewReader(build(sourceVersion, "")))
		if err != nil || p.Schema != sourceVersion {
			t.Fatal(err, p)
		}
		if err = s.RestoreProfile(ctx, id, p.Ticket, p.Name); err != nil {
			t.Fatal(err)
		}
		var version int
		if err = s.db.QueryRow("PRAGMA user_version").Scan(&version); err != nil || version != profileVersion {
			t.Fatal(err, version)
		}
	}
}

func TestConfirmedRestoreRepairsAbsentRetainedBytes(t *testing.T) {
	ctx := context.Background()
	s, id, e := Open(ctx, t.TempDir())
	if e != nil {
		t.Fatal(e)
	}
	defer s.Close()
	m := core.NewMenu(id, s)
	items, e := m.ChangeSource(ctx, core.SourceCommand{Action: "import", Name: "retained", Data: []byte("original")})
	if e != nil {
		t.Fatal(e)
	}
	item := items[0]
	var buf bytes.Buffer
	if e = m.ExportProfile(ctx, &buf); e != nil {
		t.Fatal(e)
	}
	p, e := m.InspectProfile(ctx, &buf)
	if e != nil {
		t.Fatal(e)
	}
	file := filepath.Join(s.root, id, "managed", "objects", item.ID)
	if e = os.Remove(file); e != nil {
		t.Fatal(e)
	}
	if e = m.RestoreProfile(ctx, p.Ticket, "wrong"); e == nil {
		t.Fatal("unexpected consent")
	}
	if _, e = os.Stat(file); !errors.Is(e, os.ErrNotExist) {
		t.Fatal("preview modified installed profile")
	}
	if e = m.RestoreProfile(ctx, p.Ticket, p.Name); e != nil {
		t.Fatal(e)
	}
	retained, e := m.RollbackInfo(ctx)
	if e != nil || retained == nil {
		t.Fatal(e)
	}
	if e = m.RestoreProfile(ctx, retained.Ticket, retained.Name); e != nil {
		t.Fatal(e)
	}
	result, e := s.ReadManagedFile(ctx, id, item.ID)
	if e != nil || string(result.Data) != "original" {
		t.Fatal(e)
	}
}
