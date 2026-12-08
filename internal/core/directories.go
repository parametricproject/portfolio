package core

import (
	"context"
	"errors"
	"net/url"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

type DirectoryEntry struct {
	OriginalTitle string `json:"originalTitle,omitempty"`
	CreatedAt     string `json:"createdAt,omitempty"`
	ModifiedAt    string `json:"modifiedAt,omitempty"`
	ID            string `json:"id"`
	Parent        string `json:"parent"`
	Kind          string `json:"kind"`
	Label         string `json:"label"`
	Body          string `json:"body"`
}
type DirectoryTree struct {
	QuickNoteDestination string           `json:"quickNoteDestination,omitempty"`
	Revision             int64            `json:"revision"`
	Entries              []DirectoryEntry `json:"entries"`
}
type DirectoryChange struct {
	DirectoryEntry
	Action   string `json:"action"`
	Before   string `json:"before"`
	Confirm  bool   `json:"confirm"`
	Revision *int64 `json:"revision"`
}
type Directories interface {
	Directory(context.Context, string, string) (DirectoryTree, error)
	ChangeDirectory(context.Context, string, string, DirectoryChange) (string, error)
}

var ErrDirectory = errors.New("invalid directory operation")

func treeAllowed(tree string) bool { return tree == "skills" || tree == "interests" || tree == "notes" }

func (m *Menu) Directory(ctx context.Context, tree string) (DirectoryTree, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !treeAllowed(tree) {
		return DirectoryTree{}, ErrDirectory
	}
	d, err := m.profiles.Directory(ctx, m.active, tree)
	if tree == "notes" {
		for i := range d.Entries {
			e := &d.Entries[i]
			if e.Kind == "text" {
				e.Label = noteTitle(e.Body)
				if e.Label == "" {
					e.Label = e.OriginalTitle
				}
			}
		}
	}
	return d, err
}
func (m *Menu) ChangeDirectory(ctx context.Context, tree string, in DirectoryChange) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !treeAllowed(tree) || in.Revision == nil || *in.Revision < 0 {
		return "", ErrDirectory
	}
	switch in.Action {
	case "create", "edit":
		if (in.Action == "create") != (in.ID == "") {
			return "", ErrDirectory
		}
		if tree == "notes" && in.Kind == "text" {
			if in.Label != "" || (in.Action == "create" && in.Parent == "") {
				return "", ErrDirectory
			}
			in.Label = noteTitle(in.Body)
			if in.Label == "" {
				return "", ErrDirectory
			}
		} else if in.Kind == "milestone" {
			if tree != "skills" || in.Action != "create" || in.Label != "" || !nativeID.MatchString(in.Body) {
				return "", ErrDirectory
			}
		} else {
			var err error
			in.Label, err = profileName(in.Label)
			if err != nil {
				return "", ErrDirectory
			}
		}
		switch in.Kind {
		case "milestone":
		case "directory":
			if in.Body != "" {
				return "", ErrDirectory
			}
		case "text":
			if !utf8.ValidString(in.Body) || len(in.Body) > 8192 || strings.ContainsRune(in.Body, 0) {
				return "", ErrDirectory
			}
		case "url":
			if tree == "notes" {
				return "", ErrDirectory
			}
			u, err := url.Parse(in.Body)
			if err != nil || len(in.Body) > 2048 || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || u.User != nil || strings.Contains(in.Body, "\\") || strings.IndexFunc(in.Body, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }) >= 0 {
				return "", ErrDirectory
			}
		default:
			return "", ErrDirectory
		}
	case "setQuickNoteDestination":
		if tree != "notes" {
			return "", ErrDirectory
		}
	case "move":
		if in.ID == "" {
			return "", ErrDirectory
		}
	case "delete":
		if in.ID == "" || !in.Confirm {
			return "", ErrDirectory
		}
	default:
		return "", ErrDirectory
	}
	return m.profiles.ChangeDirectory(ctx, m.active, tree, in)
}

// Sentence extraction is deterministic. Normalize display whitespace only.
var sentenceEnd = regexp.MustCompile(`([.!?]+["”’')\]]*( |$)|[。！？]+["”’」』]*)`)

func noteTitle(body string) string {
	text := strings.Join(strings.Fields(body), " ")
	if end := sentenceEnd.FindStringIndex(text); end != nil {
		return strings.TrimSpace(text[:end[1]])
	}
	return text
}
