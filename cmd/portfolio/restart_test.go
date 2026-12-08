package main

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"portfolio/internal/core"
	"portfolio/internal/storage"
)

// Two independent processes use the same XDG root. Seed only a test-owned
// installation, never the operator's persistent POC installation.
func TestProcessRestart(t *testing.T) {
	args := os.Args
	if len(args) >= 4 && args[len(args)-4] == "--restart-worker" {
		restartWorker(t, args[len(args)-3], args[len(args)-2], args[len(args)-1])
		return
	}
	home := t.TempDir()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	phase := func(name, id string) string {
		t.Helper()
		cmd := exec.Command(exe, "-test.run=^TestProcessRestart$", "--", "--restart-worker", name, home, id)
		cmd.Env = append(os.Environ(), "XDG_DATA_HOME="+home)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("%s: %s (%v)", name, out, err)
		}
		return string(out)
	}
	out := phase("seed", "")
	_, tail, ok := strings.Cut(out, "selected=")
	if !ok {
		t.Fatal(out)
	}
	id, _, _ := strings.Cut(tail, "\n")
	phase("reopen", id)
}

func restartWorker(t *testing.T, phase, wantHome, wantID string) {
	home, err := dataHome()
	if err != nil || home != wantHome {
		t.Fatal("unexpected test data home", err)
	}
	ctx := context.Background()
	s, id, err := storage.Open(ctx, home)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	menu := core.NewMenu(id, s)
	if phase == "seed" {
		p, err := menu.Create(ctx, "Restart fixture")
		if err != nil {
			t.Fatal(err)
		}
		if _, err = menu.Switch(ctx, p.ID); err != nil {
			t.Fatal(err)
		}
		prefs := core.Defaults()
		prefs.Bindings["ArrowRight"] = "l"
		prefs.ShowOverlayHints = false
		if _, err = menu.SavePreferences(ctx, prefs); err != nil {
			t.Fatal(err)
		}
		rev := int64(0)
		_, err = menu.ChangeDirectory(ctx, "interests", core.DirectoryChange{Action: "create", Revision: &rev, DirectoryEntry: core.DirectoryEntry{Kind: "text", Label: "Process fixture", Body: "Saved before shutdown"}})
		if err != nil {
			t.Fatal(err)
		}
		folder, err := menu.ChangeDirectory(ctx, "notes", core.DirectoryChange{Action: "create", Revision: &rev, DirectoryEntry: core.DirectoryEntry{Kind: "directory", Label: "Records"}})
		if err != nil {
			t.Fatal(err)
		}
		rev++
		_, err = menu.ChangeDirectory(ctx, "notes", core.DirectoryChange{Action: "create", Revision: &rev, DirectoryEntry: core.DirectoryEntry{Kind: "text", Parent: folder, Body: "Persistent body"}})
		if err != nil {
			t.Fatal(err)
		}
		due := int64(1)
		if err = menu.ChangeReminder(ctx, core.ReminderChange{Action: "create", Title: "Due reminder", Due: &due}); err != nil {
			t.Fatal(err)
		}
		scheduler, cancel := context.WithTimeout(ctx, 8*time.Second)
		defer cancel()
		delivered := false
		menu.RunScheduler(scheduler, func(n int64, err error) {
			if n != 1 || err != nil {
				t.Fatal(n, err)
			}
			delivered = true
			cancel()
		})
		if !delivered {
			t.Fatal("scheduler failed to deliver due notification")
		}
		project, err := menu.CreateProject(ctx, "Process project")
		if err != nil {
			t.Fatal(err)
		}
		snapshot, err := menu.Projects(ctx)
		if err != nil {
			t.Fatal(err)
		}
		env := snapshot.Environment
		_, err = menu.CreateFocus(ctx, core.FocusScope{ProjectID: project.ID, WorkspaceID: snapshot.Workspaces.Selected, WorkspaceRevision: 1, EnvironmentRevision: env.Revision}, core.FocusCreation{RequestID: "41863367-0df3-42b2-b684-4cef792331ba", Revision: 1})
		if err != nil {
			t.Fatal(err)
		}
		set, err := menu.ChangeWorkspace(ctx, core.WorkspaceChange{ProjectID: project.ID, EnvironmentRevision: &env.Revision, Revision: 1, Action: "create", Name: "Persistent workspace"})
		if err != nil {
			t.Fatal(err)
		}
		if _, err = menu.SaveViewport(ctx, core.ViewportChange{ProjectID: project.ID, WorkspaceID: set.Selected, EnvironmentRevision: env.Revision, WorkspaceRevision: set.Revision, Viewport: core.Viewport{X: 98765, Y: 345, Height: 600, Zoom: 1.5, Revision: set.Viewport.Revision}}); err != nil {
			t.Fatal(err)
		}
		fmt.Println("selected=" + p.ID + "/" + project.ID + "/" + set.Selected)
		return
	}
	profileID, rest, ok := strings.Cut(wantID, "/")
	projectID, workspaceID, _ := strings.Cut(rest, "/")
	if phase != "reopen" || !ok || id != profileID {
		t.Fatal("selected identity did not survive restart")
	}
	snap, err := menu.Projects(ctx)
	if err != nil || snap.Environment.ProjectID != "" || len(snap.Projects) != 1 || snap.Projects[0].ID != projectID {
		t.Fatal(snap, err)
	}
	env, err := menu.LaunchProject(ctx, projectID, snap.Projects[0].Revision, snap.Environment.Revision)
	if err != nil {
		t.Fatal(err)
	}
	reopened, err := menu.Projects(ctx)
	if err != nil || reopened.Workspaces == nil || len(reopened.Workspaces.Entries) != 2 || reopened.Workspaces.Selected != workspaceID || reopened.Workspaces.Viewport != (core.Viewport{X: 98765, Y: 345, Height: 600, Zoom: 1.5, Revision: 2}) {
		t.Fatal(reopened, err)
	}
	if _, err = menu.ReturnFromProject(ctx, projectID, env.Revision, false); err != nil {
		t.Fatal(err)
	}
	notes, err := menu.Directory(ctx, "notes")
	if err != nil || len(notes.Entries) != 2 || notes.Entries[1].Body != "Persistent body" {
		t.Fatal(notes, err)
	}
	due, err := menu.DueCount(ctx)
	if err != nil || due != 1 {
		t.Fatal(due, err)
	}
	tree, err := menu.Directory(ctx, "interests")
	if err != nil || tree.Revision != 1 || len(tree.Entries) != 1 || tree.Entries[0].Body != "Saved before shutdown" {
		t.Fatal(tree, err)
	}
	settings, err := menu.Settings(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(settings.Profiles) != 2 || settings.Preferences.Bindings["ArrowRight"] != "l" || settings.Preferences.ShowOverlayHints {
		t.Fatal(settings)
	}
	active, err := menu.Profile(ctx)
	if err != nil || active.Name != "Restart fixture" {
		t.Fatal(active, err)
	}
	for _, p := range settings.Profiles {
		if p.ID == id {
			continue
		}
		if _, err = menu.Switch(ctx, p.ID); err != nil {
			t.Fatal(err)
		}
		notes, err := menu.Directory(ctx, "notes")
		if err != nil || len(notes.Entries) != 0 {
			t.Fatal(notes, err)
		}
		original, err := menu.Settings(ctx)
		if err != nil || original.Preferences.Bindings["ArrowRight"] != "ArrowRight" {
			t.Fatal("profile isolation", err)
		}
	}
}
