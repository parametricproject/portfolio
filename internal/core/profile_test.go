package core

import (
	"context"
	"errors"
	"strings"
	"testing"
)

type fixture struct {
	Installation
	Directories
	Reminders
	Projects
	profile Profile
	target  string
}

func (f *fixture) Read(_ context.Context, id string) (Profile, error) {
	f.target = id
	return f.profile, nil
}
func (f *fixture) Rename(_ context.Context, id, name string, _ int64) (Profile, error) {
	f.target = id
	f.profile.Name = name
	return f.profile, nil
}
func TestOwnershipAndValidation(t *testing.T) {
	f := &fixture{profile: Profile{ID: "active"}}
	menu := NewMenu("active", f)
	ctx := context.Background()
	for _, name := range []string{"", "  ", "a\nb", strings.Repeat("x", 81)} {
		if _, err := menu.Rename(ctx, name, 1); !errors.Is(err, ErrInvalid) {
			t.Fatal(err)
		}
	}
	if _, err := menu.Rename(ctx, "valid", 0); !errors.Is(err, ErrInvalid) {
		t.Fatal(err)
	}
	p, err := menu.Rename(ctx, "  Test / < &  ", 1)
	if err != nil || p.Name != "Test / < &" || f.target != "active" {
		t.Fatal(p, err)
	}
	f.profile.ID = "other"
	if _, err := menu.Profile(ctx); !errors.Is(err, ErrOwnership) {
		t.Fatal(err)
	}
}
