package storage

import (
	"context"
	"errors"
	"testing"

	"portfolio/internal/core"
)

func TestQuickNoteDestination(t *testing.T) {
	ctx := context.Background()
	home := t.TempDir()
	s, owner, err := Open(ctx, home)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { s.Close() }()
	m := core.NewMenu(owner, s)
	notes := func() core.DirectoryTree {
		t.Helper()
		n, e := m.Directory(ctx, "notes")
		if e != nil {
			t.Fatal(e)
		}
		return n
	}
	write := func(action, id, parent, kind, label, body string, rev int64, want error) string {
		t.Helper()
		result, e := m.ChangeDirectory(ctx, "notes", core.DirectoryChange{Action: action, Revision: &rev, Confirm: true, DirectoryEntry: core.DirectoryEntry{ID: id, Parent: parent, Kind: kind, Label: label, Body: body}})
		if !errors.Is(e, want) {
			t.Fatalf("%s: %v, want %v", action, e, want)
		}
		return result
	}
	folder := write("create", "", "", "directory", "Top", "", 0, nil)
	child := write("create", "", folder, "directory", "Child", "", 1, nil)
	write("setQuickNoteDestination", child, "", "", "", "", 2, nil)
	write("create", "", child, "text", "", "Body. More.", 2, core.ErrConflict)
	note := write("create", "", child, "text", "", "Body. More.", 3, nil)
	write("setQuickNoteDestination", note, "", "", "", "", 4, core.ErrDirectory)
	write("edit", child, "", "directory", "Renamed", "", 4, nil)
	if err = s.Close(); err != nil {
		t.Fatal(err)
	}
	s, owner, err = Open(ctx, home)
	if err != nil {
		t.Fatal(err)
	}
	m = core.NewMenu(owner, s)
	if n := notes(); n.QuickNoteDestination != child || n.Revision != 5 {
		t.Fatal(n)
	}
	other, err := m.Create(ctx, "Other")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = m.Switch(ctx, other.ID); err != nil {
		t.Fatal(err)
	}
	if n := notes(); n.QuickNoteDestination != "" || len(n.Entries) != 0 {
		t.Fatal(n)
	}
	write("setQuickNoteDestination", child, "", "", "", "", 0, core.ErrDirectory)
	if _, err = m.Switch(ctx, owner); err != nil {
		t.Fatal(err)
	}
	write("delete", folder, "", "", "", "", 5, nil)
	if n := notes(); n.QuickNoteDestination != "" || n.Revision != 6 {
		t.Fatal(n)
	}
	write("create", "", child, "text", "", "Stale.", 6, core.ErrDirectory)
}
