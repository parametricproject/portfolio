package storage

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"portfolio/internal/core"
)

func TestDirectoryLifecycle(t *testing.T) {
	ctx := context.Background()
	home := t.TempDir()
	store, owner, err := Open(ctx, home)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { store.Close() }()
	menu := core.NewMenu(owner, store)
	tree := func(scope string) core.DirectoryTree {
		t.Helper()
		v, e := menu.Directory(ctx, scope)
		if e != nil {
			t.Fatal(e)
		}
		return v
	}
	mutate := func(scope string, input core.DirectoryChange, want error) string {
		t.Helper()
		v := tree(scope)
		input.Revision = &v.Revision
		id, e := menu.ChangeDirectory(ctx, scope, input)
		if !errors.Is(e, want) {
			t.Fatalf("%s: got %v, want %v", input.Action, e, want)
		}
		after := tree(scope)
		if want == nil && after.Revision != v.Revision+1 || want != nil && after.Revision != v.Revision {
			t.Fatal("non-atomic revision")
		}
		return id
	}
	add := func(scope, parent, kind, label, body string) string {
		return mutate(scope, core.DirectoryChange{Action: "create", DirectoryEntry: core.DirectoryEntry{Parent: parent, Kind: kind, Label: label, Body: body}}, nil)
	}
	move := func(id, parent, before string, want error) {
		mutate("skills", core.DirectoryChange{Action: "move", DirectoryEntry: core.DirectoryEntry{ID: id, Parent: parent}, Before: before}, want)
	}
	if len(tree("skills").Entries) != 0 || len(tree("interests").Entries) != 0 {
		t.Fatal("unexpected seeded data")
	}
	a := add("skills", "", "directory", "A", "")
	b := add("skills", "", "directory", "B", "")
	sub := add("skills", a, "directory", "Sub", "")
	leaf := add("skills", sub, "text", "Note", "<literal>\ntext")
	link := add("skills", a, "url", "Link", "https://example.org/ref")
	other := add("interests", "", "directory", "A", "")
	move(a, sub, "", core.ErrDirectory)
	move(a, a, "", core.ErrDirectory)
	move(leaf, link, "", core.ErrDirectory)
	move(leaf, other, "", core.ErrDirectory)
	move(leaf, a, b, core.ErrDirectory)
	move(b, "", a, nil)
	move(sub, b, "", nil)
	id := mutate("skills", core.DirectoryChange{Action: "edit", DirectoryEntry: core.DirectoryEntry{ID: sub, Kind: "directory", Label: "Renamed"}}, nil)
	if id != sub {
		t.Fatal("rename changed identity")
	}
	edit := core.DirectoryChange{Action: "edit", DirectoryEntry: core.DirectoryEntry{ID: leaf, Kind: "text", Label: "Edited", Body: "new body"}}
	mutate("skills", edit, nil)
	mutate("skills", core.DirectoryChange{Action: "edit", DirectoryEntry: core.DirectoryEntry{ID: link, Kind: "url", Label: "Edited URL", Body: "http://example.org/updated"}}, nil)
	stale := int64(0)
	edit.Revision = &stale
	if _, err = menu.ChangeDirectory(ctx, "skills", edit); !errors.Is(err, core.ErrConflict) {
		t.Fatal(err)
	}
	p, err := menu.Create(ctx, "Other")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = menu.Switch(ctx, p.ID); err != nil {
		t.Fatal(err)
	}
	if len(tree("skills").Entries) != 0 {
		t.Fatal("profile data leaked")
	}
	mutate("skills", edit, core.ErrDirectory)
	if _, err = menu.Switch(ctx, owner); err != nil {
		t.Fatal(err)
	}
	if err = store.Close(); err != nil {
		t.Fatal(err)
	}
	store, owner, err = Open(ctx, home)
	if err != nil {
		t.Fatal(err)
	}
	menu = core.NewMenu(owner, store)
	rows := tree("skills").Entries
	if len(rows) != 5 || rows[0].ID != b || rows[1].ID != a {
		t.Fatal("root order lost", rows)
	}
	byID := map[string]core.DirectoryEntry{}
	for _, r := range rows {
		byID[r.ID] = r
	}
	if byID[sub].Parent != b || byID[sub].Label != "Renamed" || byID[leaf].Parent != sub || byID[leaf].Body != "new body" || byID[link].Body != "http://example.org/updated" {
		t.Fatal(byID)
	}
	del := core.DirectoryChange{Action: "delete", DirectoryEntry: core.DirectoryEntry{ID: b}}
	mutate("skills", del, core.ErrDirectory)
	del.Confirm = true
	mutate("skills", del, nil)
	if len(tree("skills").Entries) != 2 || len(tree("interests").Entries) != 1 {
		t.Fatal("wrong deletion scope")
	}
	var tombstones int
	if err = store.db.QueryRow("SELECT count(*) FROM directory_entries WHERE deleted=1 AND label='' AND body='' AND parent IS NULL").Scan(&tombstones); err != nil || tombstones != 3 {
		t.Fatal(tombstones, err)
	}
}

// Recreate the previous schema from its unchanged SQL, including a preference
// and a file already owned by the profile, before opening it in the new build.
func TestDirectoryUpgradeFromVersionTwo(t *testing.T) {
	ctx := context.Background()
	home := t.TempDir()
	id := newID()
	root := filepath.Join(home, "portfolio")
	dir := filepath.Join(root, "profiles", id)
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	for _, f := range []struct{ path, schema, seed string }{
		{filepath.Join(root, "registry.sqlite3"), registrySchema + registryUpgrade, "PRAGMA application_id=0x504f5252; INSERT INTO profiles VALUES(?,'ready',1)"},
		{filepath.Join(dir, "profile.sqlite3"), profileSchema + profileUpgrade, "PRAGMA application_id=0x504f5250; INSERT INTO profile VALUES(1,?,'Existing',7,'t','t'); INSERT INTO preferences SELECT id,'{}',0,9 FROM profile"},
	} {
		db, err := openDB(f.path, true)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = db.Exec(f.schema + "PRAGMA user_version=2;"); err != nil {
			t.Fatal(err)
		}
		if _, err = db.Exec(f.seed, id); err != nil {
			t.Fatal(err)
		}
		db.Close()
	}
	file := filepath.Join(dir, "existing-content")
	if err := os.WriteFile(file, []byte("original"), 0600); err != nil {
		t.Fatal(err)
	}
	s, active, err := Open(ctx, home)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	p, err := s.Read(ctx, active)
	if err != nil || active != id || p.Name != "Existing" || p.Revision != 7 {
		t.Fatal(p, err)
	}
	prefs, err := s.Preferences(ctx, id)
	if err != nil || prefs.ShowOverlayHints || prefs.Revision != 9 {
		t.Fatal(prefs, err)
	}
	d, err := s.Directory(ctx, id, "skills")
	if err != nil || len(d.Entries) != 0 || d.Revision != 0 {
		t.Fatal(d, err)
	}
	if data, err := os.ReadFile(file); err != nil || string(data) != "original" {
		t.Fatal("changed existing content", err)
	}
}

func TestVersionThreeContentAndNotes(t *testing.T) {
	ctx := context.Background()
	db, err := openDB(filepath.Join(t.TempDir(), "profile.sqlite3"), true)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	_, err = db.Exec(profileSchema + profileUpgrade + directoryUpgrade + `
 PRAGMA application_id=0x504f5250; PRAGMA user_version=3;
 INSERT INTO profile VALUES(1,'p','Consumer',7,'t','t');
 INSERT INTO directory_versions VALUES('p','skills',2),('p','interests',1);
 INSERT INTO directory_entries VALUES
 ('folder','p','skills',NULL,'directory','Existing','','0','created','modified',1,0),
 ('entry','p','skills','folder','text','Practice','original',0,'created','modified',2,0),
 ('link','p','interests',NULL,'url','Reference','https://example.org',0,'created','modified',1,0);
 `)
	if err != nil {
		t.Fatal(err)
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	if err = migrate(ctx, tx, 0x504f5250, profileSchema, false); err != nil {
		t.Fatal(err)
	}
	if err = tx.Commit(); err != nil {
		t.Fatal(err)
	}
	store := &Store{db: db}
	menu := core.NewMenu("p", store)
	skills, err := menu.Directory(ctx, "skills")
	if err != nil || skills.Revision != 2 || len(skills.Entries) != 2 || skills.Entries[1].ID != "entry" || skills.Entries[1].Parent != "folder" || skills.Entries[1].Body != "original" {
		t.Fatal(skills, err)
	}
	interests, err := menu.Directory(ctx, "interests")
	if err != nil || interests.Revision != 1 || len(interests.Entries) != 1 || interests.Entries[0].ID != "link" {
		t.Fatal(interests, err)
	}
	notes, err := menu.Directory(ctx, "notes")
	if err != nil || len(notes.Entries) != 0 {
		t.Fatal(notes, err)
	}
	write := func(in core.DirectoryChange, want error) string {
		t.Helper()
		in.Revision = &notes.Revision
		id, err := menu.ChangeDirectory(ctx, "notes", in)
		if !errors.Is(err, want) {
			t.Fatal(err, want)
		}
		notes, err = menu.Directory(ctx, "notes")
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	input := core.DirectoryChange{Action: "create", DirectoryEntry: core.DirectoryEntry{Kind: "directory", Label: "Folder"}}
	folder := write(input, nil)
	input.Kind = "url"
	input.Body = "https://example.org"
	write(input, core.ErrDirectory)
	input.Kind = "text"
	input.Parent = folder
	input.Label = ""
	input.Body = "line one\nline two"
	id := write(input, nil)
	created := notes.Entries[1].CreatedAt
	input.ID = id
	input.Action = "edit"
	input.Label = ""
	input.Body = "new body"
	write(input, nil)
	note := notes.Entries[1]
	if note.ID != id || note.Label != "new body" || note.Body != "new body" || created == "" || created != note.CreatedAt || note.ModifiedAt == created {
		t.Fatal(note)
	}
	input.Action = "move"
	input.Parent = ""
	write(input, core.ErrDirectory)
	input.Action = "delete"
	input.Confirm = true
	write(input, nil)
	if len(notes.Entries) != 1 || notes.Entries[0].ID != folder {
		t.Fatal(notes)
	}
}

func TestLegacyNotePlacement(t *testing.T) {
	ctx := context.Background()
	db, err := openDB(filepath.Join(t.TempDir(), "profile.sqlite3"), true)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	_, err = db.Exec(profileSchema + profileUpgrade + directoryUpgrade + notesReminderUpgrade + `
 PRAGMA application_id=0x504f5250; PRAGMA user_version=4;
 INSERT INTO profile VALUES(1,'p','Test',1,'t','t');
 INSERT INTO directory_versions VALUES('p','notes',3);
 INSERT INTO directory_entries VALUES
 ('folder','p','notes',NULL,'directory','Chosen','','0','created','edited',1,0),
 ('loose','p','notes',NULL,'text','Original loose title','  First sentence.  Second sentence.',1,'created','edited',2,0),
 ('filed','p','notes','folder','text','Original empty note','',0,'created','edited',3,0);
 `)
	if err != nil {
		t.Fatal(err)
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	if err = migrate(ctx, tx, 0x504f5250, profileSchema, false); err != nil {
		t.Fatal(err)
	}
	if err = tx.Commit(); err != nil {
		t.Fatal(err)
	}
	menu := core.NewMenu("p", &Store{db: db})
	notes, err := menu.Directory(ctx, "notes")
	if err != nil || len(notes.Entries) != 3 || notes.Revision != 3 {
		t.Fatal(notes, err)
	}
	loose, filed := notes.Entries[1], notes.Entries[2]
	if loose.ID != "loose" || loose.Parent != "" || loose.CreatedAt != "created" || loose.ModifiedAt != "edited" || loose.OriginalTitle != "Original loose title" || loose.Body != "  First sentence.  Second sentence." || loose.Label != "First sentence." {
		t.Fatal(loose)
	}
	if filed.ID != "filed" || filed.Parent != "folder" || filed.Body != "" || filed.Label != "Original empty note" || filed.OriginalTitle != filed.Label {
		t.Fatal(filed)
	}
	change := core.DirectoryChange{Action: "move", Revision: &notes.Revision, DirectoryEntry: core.DirectoryEntry{ID: "loose", Parent: "folder"}}
	if _, err = menu.ChangeDirectory(ctx, "notes", change); err != nil {
		t.Fatal(err)
	}
	notes, err = menu.Directory(ctx, "notes")
	if err != nil {
		t.Fatal(err)
	}
	moved := notes.Entries[2]
	loose.Parent = "folder"
	if moved != loose {
		t.Fatal(moved, loose)
	}
	change.Action = "edit"
	change.Kind = "text"
	change.Body = "Changed! More."
	if _, err = menu.ChangeDirectory(ctx, "notes", change); err != nil {
		t.Fatal(err)
	}
	notes, err = menu.Directory(ctx, "notes")
	if err != nil || notes.Entries[2].ID != loose.ID || notes.Entries[2].Label != "Changed!" || notes.Entries[2].OriginalTitle != loose.OriginalTitle {
		t.Fatal(notes, err)
	}
	change.Action = "create"
	change.ID = ""
	change.Parent = ""
	if _, err = menu.ChangeDirectory(ctx, "notes", change); !errors.Is(err, core.ErrDirectory) {
		t.Fatal(err)
	}
}
