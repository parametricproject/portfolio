package core

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestDirectoryValidation(t *testing.T) {
	m := NewMenu("owner", nil)
	rev := int64(0)
	for _, entry := range []DirectoryEntry{
		{Kind: "url", Label: "Link", Body: "javascript:alert(1)"}, {Kind: "url", Label: "Link", Body: "file:///etc/passwd"},
		{Kind: "url", Label: "Link", Body: "//example.org"}, {Kind: "url", Label: "Link", Body: "https://user:secret@example.org"},
		{Kind: "url", Label: "Link", Body: "https://example.org\\wrong"}, {Kind: "url", Label: "Link", Body: "https://example.org/\n"},
		{Kind: "file", Label: "Unsupported"}, {Kind: "directory", Label: "  "}, {Kind: "directory", Label: "Dir", Body: "x"},
		{Kind: "text", Label: "Large", Body: strings.Repeat("x", 8193)},
	} {
		_, err := m.ChangeDirectory(context.Background(), "skills", DirectoryChange{DirectoryEntry: entry, Action: "create", Revision: &rev})
		if !errors.Is(err, ErrDirectory) {
			t.Fatal(entry.Kind, err)
		}
	}
	if _, err := m.Directory(context.Background(), "projects"); !errors.Is(err, ErrDirectory) {
		t.Fatal(err)
	}
}

func TestNoteTitle(t *testing.T) {
	for body, want := range map[string]string{
		" First\n sentence.  Second one.": "First sentence.",
		"A 3.14 measurement? Yes.":        "A 3.14 measurement?",
		"“Ready?!” Next.":                 "“Ready?!”",
		"最初。次。":                           "最初。",
		"No punctuation\nor title":        "No punctuation or title",
		" \t\n":                           "",
	} {
		if got := noteTitle(body); got != want {
			t.Errorf("%q: got %q, want %q", body, got, want)
		}
	}
}
