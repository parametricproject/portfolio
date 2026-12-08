// SPDX-License-Identifier: Apache-2.0
package storage

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"portfolio/internal/core"
)

func TestStoppedHostMigrationWithNativeContents(t *testing.T) {
	ctx := context.Background()
	from, to := t.TempDir(), t.TempDir()
	store, id, err := Open(ctx, from)
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	check(err)
	const first = "source disposable verifier"
	const replacement = "destination disposable verifier"
	check(store.SetOwnerPassword(ctx, first, false))
	m := core.NewMenu(id, store)
	original, err := os.ReadFile("../raster/testdata/oriented-alpha.webp")
	check(err)
	file, err := m.ImportMedia(ctx, "fixture.webp", "", bytes.NewReader(original))
	check(err)
	project, err := m.CreateProject(ctx, "Migration")
	check(err)
	snap, err := m.Projects(ctx)
	check(err)
	scope := core.FocusScope{ProjectID: project.ID, WorkspaceID: snap.Workspaces.Selected, WorkspaceRevision: snap.Workspaces.Revision, EnvironmentRevision: snap.Environment.Revision}
	receipt, err := m.CreateFocus(ctx, scope, core.FocusCreation{RequestID: testRequestID, Revision: 1, InitialType: core.TextType})
	check(err)
	detail, err := m.FocusDetail(ctx, scope, receipt.FocusID)
	check(err)
	for _, kind := range []string{core.KanbanType, core.TableType, core.ChartType, core.SheetType, core.DrawType, core.ImageType, core.MilestoneType, core.ListType} {
		cmd := core.ElementChange{Action: "create", Type: kind, FocusID: receipt.FocusID, Revision: detail.Focus.Revision}
		if kind == core.ImageType {
			cmd.Rect = core.Rect{Width: 160, Height: 80}
			cmd.Image = &core.ImageContent{SourceID: file.ID, Crop: core.Crop{Width: 1, Height: 1}, Fit: "contain", Opacity: 1, Aspect: true}
		}
		if kind == core.DrawType {
			cmd.Rect = core.Rect{Width: 160, Height: 80}
			cmd.Draw = &core.DrawContent{Kind: "arrow", Points: []core.Point{{}, {X: 1, Y: 1}}, Stroke: "#112233", Opacity: 1, Width: 2}
		}
		detail, err = m.ChangeElements(ctx, scope, cmd)
		check(err)
	}
	if len(detail.Elements) != 9 {
		t.Fatal(len(detail.Elements))
	}
	create := func(q core.SourceCommand) core.NativeSource {
		t.Helper()
		items, e := m.ChangeSource(ctx, q)
		check(e)
		for _, v := range items {
			if v.Name == q.Name {
				return v
			}
		}
		t.Fatal(q.Name)
		return core.NativeSource{}
	}
	domain := create(core.SourceCommand{Action: "domain", Name: "Research"})
	a := create(core.SourceCommand{Action: "entity", Domain: domain.ID, Name: "One"})
	b := create(core.SourceCommand{Action: "entity", Domain: domain.ID, Name: "Two"})
	_, err = m.Relationships(ctx, core.EdgeRequest{Action: "create", SourceID: a.ID, TargetID: b.ID, SourceRevision: 1, TargetRevision: 1, Name: "uses"})
	check(err)
	edges, err := m.Relationships(ctx, core.EdgeRequest{Action: "list", EntityID: a.ID})
	check(err)
	due := int64(1)
	check(store.WriteReminder(ctx, id, core.ReminderChange{Action: "create", Title: "Already due", Due: &due}))
	_, n, err := store.ScheduleNext(ctx, "", due)
	check(err)
	if n != 1 {
		t.Fatal(n)
	}
	generation, err := store.Generation(ctx, id)
	check(err)
	check(store.Close())
	check(os.CopyFS(to, os.DirFS(from)))
	check(filepath.WalkDir(from, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		sub, err := filepath.Rel(from, path)
		if err != nil {
			return err
		}
		return os.Chmod(filepath.Join(to, sub), info.Mode().Perm())
	}))
	migrated, got, err := Open(ctx, to)
	check(err)
	defer migrated.Close()
	if got != id {
		t.Fatal("changed profile identity")
	}
	gen, err := migrated.Generation(ctx, id)
	check(err)
	if gen != generation {
		t.Fatal("changed generation")
	}
	check(migrated.SetOwnerPassword(ctx, replacement, true))
	if _, e := migrated.VerifyOwnerPassword(ctx, first); !errors.Is(e, ErrOwnerCredential) {
		t.Fatal(e)
	}
	_, err = migrated.VerifyOwnerPassword(ctx, replacement)
	check(err)
	menu := core.NewMenu(id, migrated)
	snapshot, err := menu.Projects(ctx)
	check(err)
	env, err := menu.LaunchProject(ctx, project.ID, snapshot.Projects[0].Revision, snapshot.Environment.Revision)
	check(err)
	scope.EnvironmentRevision = env.Revision
	after, err := menu.FocusDetail(ctx, scope, receipt.FocusID)
	check(err)
	if !reflect.DeepEqual(detail, after) {
		t.Fatal("Workbench contents or identities changed during migration")
	}
	afterEdges, err := menu.Relationships(ctx, core.EdgeRequest{Action: "list", EntityID: a.ID})
	check(err)
	if !reflect.DeepEqual(afterEdges, edges) {
		t.Fatal("entity relationships changed")
	}
	object, _, err := migrated.OpenMedia(ctx, id, file.ID)
	check(err)
	body, err := io.ReadAll(object)
	check(err)
	check(object.Close())
	if sha256.Sum256(body) != sha256.Sum256(original) {
		t.Fatal("managed bytes changed")
	}
	_, n, err = migrated.ScheduleNext(ctx, "", due)
	check(err)
	if n != 0 {
		t.Fatal("occurrence redelivered")
	}
}

func TestWireArchiveUsesInstallationVolumeAboveTmpfsLimit(t *testing.T) {
	ctx := context.Background()
	store, id, err := Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	data := make([]byte, core.ManagedLimit)
	for i := 0; i < 9; i++ {
		data[0] = byte(i)
		if _, err = store.ImportMedia(ctx, id, fmt.Sprintf("object-%d", i), "", bytes.NewReader(data)); err != nil {
			t.Fatal(err)
		}
	}
	// A valid large download must also work without process scratch space.
	t.Setenv("TMPDIR", filepath.Join(t.TempDir(), "unavailable"))
	file, err := store.StageExport(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil || info.Size() <= 128<<20 {
		t.Fatal(info, err)
	}
	root, err := store.recoveryRoot()
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Dir(file.Name()) != root {
		t.Fatal("wire archive escaped private volume")
	}
	if _, err = os.Stat(file.Name()); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("wire archive left a named copy", err)
	}
}
