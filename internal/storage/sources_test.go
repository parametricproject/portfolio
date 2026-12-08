package storage

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"portfolio/internal/core"
	"testing"
)

func literal(s string) *string { return &s }
func TestNativeProvidersAndLiveText(t *testing.T) {
	ctx := context.Background()
	home := t.TempDir()
	s, owner, err := Open(ctx, home)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { s.Close() }()
	m := core.NewMenu(owner, s)
	write := func(cmd core.SourceCommand, want error) core.NativeSource {
		t.Helper()
		rows, e := m.ChangeSource(ctx, cmd)
		if !errors.Is(e, want) {
			t.Fatalf("%s %s: %v, want %v", cmd.Action, cmd.Name, e, want)
		}
		if e == nil && cmd.Action != "delete" {
			for _, v := range rows {
				if cmd.ID != "" && v.ID == cmd.ID || cmd.ID == "" && v.Name == cmd.Name && (cmd.Action == v.Kind || cmd.Action == "import" && v.Kind == "file") {
					return v
				}
			}
			t.Fatal("missing result", rows)
		}
		return core.NativeSource{}
	}
	domain := write(core.SourceCommand{Action: "domain", Name: "Books"}, nil)
	schema := write(core.SourceCommand{Action: "schema", ParentID: domain.ID, Name: "Rating", ValueType: "integer"}, nil)
	entity := write(core.SourceCommand{Action: "entity", Domain: domain.ID, Name: "Novel", Alias: literal("Draft")}, nil)
	value := core.SourceCommand{Action: "attribute", ParentID: entity.ID, Name: "Rating", SchemaID: schema.ID, Value: literal("3.1")}
	write(value, core.ErrInvalid)
	value.Value = literal("3")
	attr := write(value, nil)
	write(core.SourceCommand{Action: "attribute", ParentID: entity.ID, Name: "Published", ValueType: "date", Value: literal("2025-02-31")}, core.ErrInvalid)
	write(core.SourceCommand{Action: "import", Name: "../outside", Data: []byte{1}}, core.ErrInvalid)
	file := write(core.SourceCommand{Action: "import", Name: "reference.txt", Data: []byte{1, 2, 3}}, nil)
	data, err := m.ReadManagedFile(ctx, file.ID)
	if err != nil || !bytes.Equal(data.Data, []byte{1, 2, 3}) {
		t.Fatal(data, err)
	}
	p, err := m.CreateProject(ctx, "References")
	if err != nil {
		t.Fatal(err)
	}
	snap, err := m.Projects(ctx)
	if err != nil {
		t.Fatal(err)
	}
	scope := core.FocusScope{ProjectID: p.ID, WorkspaceID: snap.Workspaces.Selected, WorkspaceRevision: snap.Workspaces.Revision, EnvironmentRevision: snap.Environment.Revision}
	g, err := m.CreateFocus(ctx, scope, core.FocusCreation{Revision: 1, RequestID: testRequestID})
	if err != nil {
		t.Fatal(err)
	}
	spans := core.TextSpans{{Start: 0, End: 1, Bold: true, Reference: entity.ID}, {Start: 1, End: 2, Reference: attr.ID}, {Start: 2, End: 3, Reference: file.ID}}
	save := core.TextChange{FocusID: g.FocusID, ElementID: g.ElementID, ContentRevision: 1, Body: "\ufffc\ufffc\ufffc\n<script>", Spans: &spans}
	d, err := m.EditText(ctx, scope, save)
	if err != nil || d.Elements[0].Body != save.Body {
		t.Fatal(d, err)
	}
	d, err = m.ChangeElements(ctx, scope, core.ElementChange{FocusID: g.FocusID, Revision: d.Focus.Revision, Action: "duplicate", IDs: []string{g.ElementID}})
	if err != nil || len(d.Elements) != 2 || d.Elements[1].Spans == nil {
		t.Fatal(d, err)
	}
	update := core.SourceCommand{Action: "update", ID: entity.ID, Revision: entity.Revision, Name: "Second edition", Alias: literal("Revised")}
	entity = write(update, nil)
	write(update, core.ErrConflict)
	attr = write(core.SourceCommand{Action: "update", ID: attr.ID, Name: attr.Name, Revision: attr.Revision, Value: literal("42")}, nil)
	projection, err := m.ResolveSources(ctx, []string{entity.ID, attr.ID, file.ID})
	if err != nil || projection[0].Source.Alias != "Revised" || projection[1].Source.Value != "42" || projection[2].Status != "available" {
		t.Fatal(projection, err)
	}
	remove := func(item core.NativeSource, want error) {
		t.Helper()
		write(core.SourceCommand{Action: "delete", ID: item.ID, Revision: item.Revision, Confirm: true}, want)
	}
	remove(file, core.ErrSourceUsed)
	remove(schema, core.ErrSourceUsed)
	remove(domain, core.ErrSourceUsed)
	remove(entity, nil)
	projection, err = m.ResolveSources(ctx, []string{entity.ID, attr.ID})
	if err != nil || projection[0].Status != "missing" || projection[1].Status != "missing" {
		t.Fatal(projection, err)
	}
	save.ContentRevision = 2
	save.Body += " saved"
	if _, err = m.EditText(ctx, scope, save); err != nil {
		t.Fatal(err)
	}
	if _, err = m.ReturnFromProject(ctx, p.ID, scope.EnvironmentRevision, false); err != nil {
		t.Fatal(err)
	}
	snap, err = m.Projects(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err = m.DeleteProject(ctx, p.ID, p.Name, snap.Projects[0].Revision); err != nil {
		t.Fatal(err)
	}
	other, err := m.Create(ctx, "Other")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = m.Switch(ctx, other.ID); err != nil {
		t.Fatal(err)
	}
	projection, err = m.ResolveSources(ctx, []string{file.ID})
	if err != nil || projection[0].Status != "missing" {
		t.Fatal(projection, err)
	}
	if _, err = m.ReadManagedFile(ctx, file.ID); !errors.Is(err, core.ErrSourceMissing) {
		t.Fatal(err)
	}
	if _, err = m.Switch(ctx, owner); err != nil {
		t.Fatal(err)
	}
	if err = s.Close(); err != nil {
		t.Fatal(err)
	}
	s, owner, err = Open(ctx, home)
	if err != nil {
		t.Fatal(err)
	}
	m = core.NewMenu(owner, s)
	data, err = m.ReadManagedFile(ctx, file.ID)
	if err != nil || len(data.Data) != 3 {
		t.Fatal(data, err)
	}
	path := filepath.Join(s.root, owner, "managed", "objects", file.ID)
	if err = os.Rename(path, path+".test"); err != nil {
		t.Fatal(err)
	}
	if err = os.Symlink(path+".test", path); err != nil {
		t.Fatal(err)
	}
	projection, err = m.ResolveSources(ctx, []string{file.ID})
	if err != nil || projection[0].Status != "unavailable" {
		t.Fatal(projection, err)
	}
	if _, err = m.ReadManagedFile(ctx, file.ID); !errors.Is(err, core.ErrSourceUnavailable) {
		t.Fatal(err)
	}
	if err = os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err = os.Rename(path+".test", path); err != nil {
		t.Fatal(err)
	}
	remove(file, nil)
	if _, err = os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
}

func TestFileImportJournalRestart(t *testing.T) {
	ctx := context.Background()
	home := t.TempDir()
	s, owner, err := Open(ctx, home)
	if err != nil {
		t.Fatal(err)
	}
	tx, err := s.db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	if err = insertSource(ctx, tx, newID(), core.SourceCommand{Action: "import", Name: "queued", Data: []byte("original")}); err != nil {
		t.Fatal(err)
	}
	if err = tx.Commit(); err != nil {
		t.Fatal(err)
	}
	if err = s.Close(); err != nil {
		t.Fatal(err)
	}
	s, owner, err = Open(ctx, home)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	sources, err := s.Sources(ctx, owner)
	if err != nil || len(sources) != 1 {
		t.Fatal(sources, err)
	}
	data, err := s.ReadManagedFile(ctx, owner, sources[0].ID)
	if err != nil || string(data.Data) != "original" {
		t.Fatal(data, err)
	}
	var n int
	if err = s.db.QueryRow("SELECT count(*) FROM source_file_jobs").Scan(&n); err != nil || n != 0 {
		t.Fatal(n, err)
	}
}

func TestUnavailableImportIsIsolatedAndRecoverable(t *testing.T) {
	ctx := context.Background()
	home := t.TempDir()
	outside := t.TempDir()
	store, owner, err := Open(ctx, home)
	if err != nil {
		t.Fatal(err)
	}
	managed := filepath.Join(store.root, owner, "managed")
	if err = os.Symlink(outside, managed); err != nil {
		t.Fatal(err)
	}
	m := core.NewMenu(owner, store)
	_, err = m.ChangeSource(ctx, core.SourceCommand{Action: "import", Name: "queued", Data: []byte("recover")})
	if !errors.Is(err, core.ErrSourceUnavailable) {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(outside)
	if err != nil || len(entries) != 0 {
		t.Fatal(entries, err)
	}
	if err = store.Close(); err != nil {
		t.Fatal(err)
	}
	store, owner, err = Open(ctx, home)
	if err != nil {
		t.Fatal(err)
	}
	m = core.NewMenu(owner, store)
	rows, err := m.ChangeSource(ctx, core.SourceCommand{Action: "domain", Name: "Unaffected"})
	if err != nil || len(rows) != 2 {
		t.Fatal(rows, err)
	}
	var fileID string
	for _, row := range rows {
		if row.Kind == "file" {
			fileID = row.ID
		}
	}
	resolutions, err := m.ResolveSources(ctx, []string{fileID})
	if err != nil || resolutions[0].Status != "unavailable" {
		t.Fatal(resolutions, err)
	}
	if err = os.Remove(managed); err != nil {
		t.Fatal(err)
	}
	if err = store.Close(); err != nil {
		t.Fatal(err)
	}
	store, owner, err = Open(ctx, home)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	f, err := store.ReadManagedFile(ctx, owner, fileID)
	if err != nil || !bytes.Equal(f.Data, []byte("recover")) {
		t.Fatal(f, err)
	}
}

func TestManagedFoldersPreserveIdentitiesAndBytes(t *testing.T) {
	ctx := context.Background()
	store, owner, err := Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	m := core.NewMenu(owner, store)
	run := func(c core.SourceCommand, want error) core.NativeSource {
		t.Helper()
		rows, e := m.ChangeSource(ctx, c)
		if !errors.Is(e, want) {
			t.Fatalf("%s: %v want %v", c.Action, e, want)
		}
		for _, s := range rows {
			if c.ID != "" && s.ID == c.ID || c.ID == "" && s.Name == c.Name && s.ParentID == c.ParentID {
				return s
			}
		}
		return core.NativeSource{}
	}
	root := run(core.SourceCommand{Action: "folder", Name: "Sources"}, nil)
	child := run(core.SourceCommand{Action: "folder", Name: "Read", ParentID: root.ID}, nil)
	data := run(core.SourceCommand{Action: "import", Name: "item", ParentID: child.ID, Data: []byte("source")}, nil)
	run(core.SourceCommand{Action: "folder", Name: "ITEM", ParentID: child.ID}, core.ErrInvalid)
	run(core.SourceCommand{Action: "move", ID: root.ID, Revision: 1, ParentID: child.ID}, core.ErrInvalid)
	run(core.SourceCommand{Action: "delete", ID: child.ID, Revision: 1, Confirm: true}, core.ErrSourceUsed)
	run(core.SourceCommand{Action: "move", ID: child.ID, Revision: 1, ParentID: data.ID}, core.ErrInvalid)
	moved := run(core.SourceCommand{Action: "move", ID: data.ID, Revision: 1}, nil)
	if moved.ID != data.ID || moved.ParentID != "" || moved.Revision != 2 {
		t.Fatal(moved)
	}
	run(core.SourceCommand{Action: "move", ID: data.ID, Revision: 1, ParentID: child.ID}, core.ErrConflict)
	run(core.SourceCommand{Action: "delete", ID: child.ID, Revision: 1, Confirm: true}, nil)
	run(core.SourceCommand{Action: "delete", ID: root.ID, Revision: 1, Confirm: true}, nil)
	f, err := m.ReadManagedFile(ctx, data.ID)
	if err != nil || string(f.Data) != "source" {
		t.Fatal(f, err)
	}
}
