package storage

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"portfolio/internal/core"
)

func TestSliceGRegistryMigration(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	db, err := openDB(filepath.Join(dir, "profile.sqlite3"), true)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	owner, domain, first, second := newID(), newID(), newID(), newID()
	if err = initializeVersion(ctx, db, owner, "Legacy", true, 20); err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec(`INSERT INTO native_sources(id,kind,name,parent_id,alias) VALUES
	(?,'domain','Field research',NULL,''),(?,'entity','Site A',?,'Original'),(?,'entity','Site-A',?,'')`, domain, first, domain, second, domain)
	if err != nil {
		t.Fatal(err)
	}
	if err = preserveCompositionBeforeUpgrade(ctx, db, dir); err != nil {
		t.Fatal(err)
	}
	backups, err := filepath.Glob(filepath.Join(dir, "migration-backups", "*.sqlite3"))
	if err != nil || len(backups) != 1 {
		t.Fatal(backups, err)
	}
	if _, err = db.Exec("CREATE TABLE entity_relationships(collision INTEGER)"); err != nil {
		t.Fatal(err)
	}
	if err = initialize(ctx, db, owner, "Legacy", false); err == nil {
		t.Fatal("expected transactional migration failure")
	}
	var version, keys int
	if err = db.QueryRow("SELECT user_version,(SELECT count(*) FROM pragma_table_info('native_sources') WHERE name='source_key') FROM pragma_user_version").Scan(&version, &keys); err != nil || version != 20 || keys != 0 {
		t.Fatal(version, keys, err)
	}
	if _, err = db.Exec("DROP TABLE entity_relationships"); err != nil {
		t.Fatal(err)
	}
	if err = initialize(ctx, db, owner, "Legacy", false); err != nil {
		t.Fatal(err)
	}
	a, err := source(ctx, db, first)
	if err != nil {
		t.Fatal(err)
	}
	b, err := source(ctx, db, second)
	if err != nil {
		t.Fatal(err)
	}
	if a.Name != "Site A" || b.Name != "Site-A" || a.Key == b.Key || a.Domain != domain || b.Domain != domain || len(a.Aliases) != 1 || a.Aliases[0] != "Original" {
		t.Fatal(a, b)
	}
}

func TestRegistryAndUtilityRecovery(t *testing.T) {
	ctx := context.Background()
	home := t.TempDir()
	s, owner, err := Open(ctx, home)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { s.Close() }()
	m := core.NewMenu(owner, s)
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	create := func(q core.SourceCommand) core.NativeSource {
		t.Helper()
		rows, err := m.ChangeSource(ctx, q)
		check(err)
		for _, r := range rows {
			if r.Name == q.Name && (q.Key == nil || r.Key == *q.Key) {
				return r
			}
		}
		t.Fatal("missing created source", q.Name)
		return core.NativeSource{}
	}
	d := create(core.SourceCommand{Action: "domain", Name: "Common objects"})
	a := create(core.SourceCommand{Action: "entity", Domain: d.ID, Name: "Point", Aliases: []string{"First", "Shared"}})
	b := create(core.SourceCommand{Action: "entity", Domain: d.ID, Name: "Point", Key: literal("other"), Aliases: []string{"Shared"}})
	create(core.SourceCommand{Action: "attribute", ParentID: a.ID, Name: "Cost", ValueType: "decimal", Value: literal("2.50")})
	page, err := m.SearchSources(ctx, core.SourceSearch{Kind: "entity", Text: "shared", Limit: 1})
	check(err)
	if len(page.Items) != 1 || !page.More || !page.Ambiguous {
		t.Fatal(page)
	}
	page, err = m.SearchSources(ctx, core.SourceSearch{Kind: "entity", QualifiedID: "common_objects.point", DomainID: d.ID, AttributeName: "Cost", ValueType: "decimal", Value: "2.5"})
	check(err)
	if len(page.Items) != 1 || page.Items[0].ID != a.ID {
		t.Fatal(page)
	}
	edgeReq := core.EdgeRequest{Action: "create", SourceID: a.ID, TargetID: b.ID, SourceRevision: 1, TargetRevision: 1, Name: "uses"}
	edges, err := m.Relationships(ctx, edgeReq)
	check(err)
	edge := edges.Items[0]
	if _, err = m.Relationships(ctx, edgeReq); !errors.Is(err, core.ErrInvalid) {
		t.Fatal(err)
	}
	edgeReq.SourceID, edgeReq.TargetID = b.ID, a.ID
	_, err = m.Relationships(ctx, edgeReq)
	check(err)
	_, err = m.Relationships(ctx, core.EdgeRequest{Action: "update", ID: edge.ID, Revision: 2, SourceRevision: 1, TargetRevision: 1, Name: "used by"})
	if !errors.Is(err, core.ErrConflict) {
		t.Fatal(err)
	}
	for _, tree := range []string{"skills", "interests"} {
		rev := int64(0)
		id, err := m.ChangeDirectory(ctx, tree, core.DirectoryChange{Action: "create", Revision: &rev, DirectoryEntry: core.DirectoryEntry{Kind: "text", Label: "Context", Body: "Body"}})
		check(err)
		_, err = m.Links(ctx, core.LinkRequest{Action: "create", Context: tree, OwnerID: id, TargetID: a.ID})
		check(err)
	}
	treeRev := int64(0)
	folder, err := m.ChangeDirectory(ctx, "notes", core.DirectoryChange{Action: "create", Revision: &treeRev, DirectoryEntry: core.DirectoryEntry{Kind: "directory", Label: "Records"}})
	check(err)
	treeRev++
	note, err := m.ChangeDirectory(ctx, "notes", core.DirectoryChange{Action: "create", Revision: &treeRev, DirectoryEntry: core.DirectoryEntry{Kind: "text", Parent: folder, Body: "Shared point"}})
	check(err)
	check(m.ChangeReminder(ctx, core.ReminderChange{Action: "create", Title: "Review point"}))
	reminders, err := m.Reminders(ctx)
	check(err)
	for tree, id := range map[string]string{"notes": note, "reminders": reminders[0].ID} {
		_, err = m.Links(ctx, core.LinkRequest{Action: "create", Context: tree, OwnerID: id, TargetID: a.ID})
		check(err)
	}
	_, err = m.ChangeSource(ctx, core.SourceCommand{Action: "update", ID: a.ID, Revision: 1, Name: "Renamed", Key: literal("renamed"), Aliases: []string{"Updated", "Shared"}})
	check(err)
	page, err = m.SearchSources(ctx, core.SourceSearch{Kind: "entity", Text: "common_objects.renamed"})
	check(err)
	if len(page.Items) != 1 || page.Items[0].ID != a.ID {
		t.Fatal(page)
	}
	file := create(core.SourceCommand{Action: "import", Name: "manual.bin", Data: []byte{0, 7, 255}})
	copyReq := core.CopyRequest{ID: file.ID, Revision: 1, Name: "copy.bin"}
	copied, err := m.CopyFile(ctx, copyReq)
	check(err)
	if copied.ID == file.ID || copied.Hash != file.Hash {
		t.Fatal(file, copied)
	}
	if _, err = m.CopyFile(ctx, copyReq); err == nil {
		t.Fatal("overwrote existing file")
	}
	links, err := m.Links(ctx, core.LinkRequest{Action: "create", Context: "overlay", TargetID: copied.ID})
	check(err)
	if len(links.Items) != 1 {
		t.Fatal(links)
	}
	links, err = m.Links(ctx, core.LinkRequest{Action: "inspect", TargetID: copied.ID})
	check(err)
	if len(links.Items) != 1 || links.Items[0].Context != "overlay" {
		t.Fatal(links)
	}
	_, err = m.ChangeSource(ctx, core.SourceCommand{Action: "delete", ID: copied.ID, Revision: 1, Confirm: true})
	if !errors.Is(err, core.ErrSourceUsed) {
		t.Fatal(err)
	}
	project, err := m.CreateProject(ctx, "Shared registry")
	check(err)
	scope, _ := inkRecoveryScope(t, ctx, m)
	focus, err := m.CreateFocus(ctx, scope, core.FocusCreation{Revision: 1, RequestID: testRequestID})
	check(err)
	spans := core.TextSpans{{Start: 0, End: 1, Reference: a.ID}, {Start: 1, End: 2, Reference: file.ID}}
	_, err = m.EditText(ctx, scope, core.TextChange{FocusID: focus.FocusID, ElementID: focus.ElementID, ContentRevision: 1, Body: "\ufffc\ufffc", Spans: &spans})
	check(err)
	_, err = m.ReturnFromProject(ctx, project.ID, scope.EnvironmentRevision, false)
	check(err)
	associations, err := m.Links(ctx, core.LinkRequest{Action: "inspect", TargetID: a.ID})
	check(err)
	if len(associations.Items) != 5 {
		t.Fatal(associations)
	}
	locations, err := m.Links(ctx, core.LinkRequest{Action: "inspect", TargetID: file.ID})
	check(err)
	if len(locations.Items) != 1 || locations.Items[0].OwnerID != focus.ElementID {
		t.Fatal(locations)
	}
	snap, err := m.Projects(ctx)
	check(err)
	target := core.WorkTarget{ProjectID: project.ID, WorkspaceID: scope.WorkspaceID, FocusID: focus.FocusID, ElementID: focus.ElementID}
	nav := core.WorkNavigation{Origin: snap.Environment, Target: target, SourceID: copied.ID}
	if _, err = m.NavigateWork(ctx, nav); !errors.Is(err, core.ErrFocusMissing) {
		t.Fatal(err)
	}
	nav.SourceID = file.ID
	env, err := m.NavigateWork(ctx, nav)
	check(err)
	_, err = m.ReturnFromProject(ctx, project.ID, env.Revision, false)
	check(err)
	_, err = m.ChangeSource(ctx, core.SourceCommand{Action: "delete", ID: b.ID, Revision: 1, Confirm: true})
	check(err)
	timer, err := m.Countdown(ctx, core.TimerRequest{Action: "start", Revision: 1, Seconds: 600})
	check(err)
	timer, err = m.Countdown(ctx, core.TimerRequest{Action: "pause", Revision: timer.Revision})
	check(err)
	var backup bytes.Buffer
	check(m.ExportProfile(ctx, &backup))
	timer, err = m.Countdown(ctx, core.TimerRequest{Action: "resume", Revision: timer.Revision})
	check(err)
	for _, want := range []int64{1, 0} {
		count, err := m.NotifyDue(ctx, time.Unix(timer.Deadline+1, 0))
		check(err)
		if count != want {
			t.Fatal(count, want)
		}
	}
	preview, err := m.InspectProfile(ctx, bytes.NewReader(backup.Bytes()))
	check(err)
	check(m.RestoreProfile(ctx, preview.Ticket, preview.Name))
	check(s.Close())
	s, owner, err = Open(ctx, home)
	check(err)
	m = core.NewMenu(owner, s)
	got, err := m.Countdown(ctx, core.TimerRequest{Action: "read"})
	check(err)
	if got.State != "paused" {
		t.Fatal(got)
	}
	edges, err = m.Relationships(ctx, core.EdgeRequest{Action: "list", EntityID: a.ID})
	check(err)
	if len(edges.Items) != 2 {
		t.Fatal(edges)
	}
	for _, e := range edges.Items {
		if e.SourceMissing == e.TargetMissing {
			t.Fatal(e)
		}
	}
	got, err = m.Countdown(ctx, core.TimerRequest{Action: "resume", Revision: got.Revision})
	check(err)
	count, err := m.NotifyDue(ctx, time.Unix(got.Deadline+1, 0))
	check(err)
	if count != 0 {
		t.Fatal("restored timer redelivered", count)
	}
	associations, err = m.Links(ctx, core.LinkRequest{Action: "inspect", TargetID: a.ID})
	check(err)
	if len(associations.Items) != 5 {
		t.Fatal(associations)
	}
	rollback, err := m.RollbackInfo(ctx)
	check(err)
	if rollback == nil {
		t.Fatal("missing rollback")
	}
	check(m.RestoreProfile(ctx, rollback.Ticket, rollback.Name))
	alerts, err := m.Alerts(ctx)
	check(err)
	if len(alerts) != 1 || alerts[0].Source != "timer" {
		t.Fatal(alerts)
	}
}

func BenchmarkConcurrentRegistrySearch(b *testing.B) {
	ctx := context.Background()
	s, owner, err := Open(ctx, b.TempDir())
	if err != nil {
		b.Fatal(err)
	}
	defer s.Close()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		b.Fatal(err)
	}
	defer tx.Rollback()
	domain := newID()
	if _, err = tx.Exec("INSERT INTO native_sources(id,kind,name,source_key) VALUES(?,'domain','Research','research')", domain); err != nil {
		b.Fatal(err)
	}
	for i := range 4096 {
		id := newID()
		name := fmt.Sprintf("Site %04d", i)
		if _, err := tx.Exec("INSERT INTO native_sources(id,kind,name,source_key,parent_id,alias) VALUES(?,'entity',?,?,?,'Station')", id, name, sourceKey(name), domain); err != nil {
			b.Fatal(err)
		}
		if _, err := tx.Exec("INSERT INTO entity_aliases VALUES(?,0,'Station')", id); err != nil {
			b.Fatal(err)
		}
	}
	if err = tx.Commit(); err != nil {
		b.Fatal(err)
	}
	menu := core.NewMenu(owner, s)
	q := core.SourceSearch{Kind: "entity", Text: "station", Limit: 32, DomainID: domain}
	b.ReportAllocs()
	b.ResetTimer()
	b.RunParallel(func(pb *testing.PB) {
		for pb.Next() {
			page, err := menu.SearchSources(ctx, q)
			if err != nil || len(page.Items) != 32 || !page.More {
				b.Error(page, err)
				return
			}
		}
	})
}

func TestUpgradeStorageFailureRetry(t *testing.T) {
	for _, failure := range []string{"full", "read_only", "interrupted"} {
		t.Run(failure, func(t *testing.T) {
			ctx := context.Background()
			db, err := openDB(filepath.Join(t.TempDir(), "profile.sqlite3"), true)
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			id := newID()
			if err := initializeVersion(ctx, db, id, "Prior", true, 20); err != nil {
				t.Fatal(err)
			}
			if _, err = db.Exec("INSERT INTO native_sources(id,kind,name) VALUES(?,'domain','Retained')", newID()); err != nil {
				t.Fatal(err)
			}
			db.SetMaxOpenConns(1)
			attempt := ctx
			switch failure {
			case "read_only":
				_, err = db.Exec("PRAGMA query_only=1")
			case "full":
				var pages int
				if err = db.QueryRow("PRAGMA page_count").Scan(&pages); err == nil {
					_, err = db.Exec(fmt.Sprintf("PRAGMA max_page_count=%d", pages))
				}
			case "interrupted":
				c, cancel := context.WithCancel(ctx)
				cancel()
				attempt = c
			}
			if err != nil {
				t.Fatal(err)
			}
			if err = initialize(attempt, db, id, "Prior", false); err == nil {
				t.Fatal("unexpected migration success")
			}
			var version, count int
			if err = db.QueryRow("SELECT user_version,(SELECT count(*) FROM native_sources WHERE name='Retained') FROM pragma_user_version").Scan(&version, &count); err != nil || version != 20 || count != 1 {
				t.Fatal(version, count, err)
			}
			if _, err = db.Exec("PRAGMA query_only=0; PRAGMA max_page_count=1073741823"); err != nil {
				t.Fatal(err)
			}
			if err = initialize(ctx, db, id, "Prior", false); err != nil {
				t.Fatal(err)
			}
		})
	}
}
func TestDecimalDiscoveryKeys(t *testing.T) {
	for _, pair := range [][2]string{{"000.2500e1", "+2.5"}, {"-0.0", "0"}, {"12e-1000000000000000000", "1.2e-999999999999999999"}} {
		if decimalKey(pair[0]) != decimalKey(pair[1]) {
			t.Fatal(pair)
		}
	}
	if decimalKey("9007199254740992") == decimalKey("9007199254740993") {
		t.Fatal("lost decimal precision")
	}
}
func TestTimerExpiryBetweenPolls(t *testing.T) {
	ctx := context.Background()
	store, owner, err := Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	m := core.NewMenu(owner, store)
	first, err := m.Countdown(ctx, core.TimerRequest{Action: "start", Revision: 1, Seconds: 20})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.db.Exec("UPDATE countdown SET deadline=1"); err != nil {
		t.Fatal(err)
	}
	next, err := m.Countdown(ctx, core.TimerRequest{Action: "start", Revision: first.Revision, Seconds: 100})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []int64{1, 0} {
		count, err := m.NotifyDue(ctx, time.Unix(next.Deadline-10, 0))
		if err != nil || count != want {
			t.Fatal(count, err)
		}
	}
	alerts, err := m.Alerts(ctx)
	if err != nil || len(alerts) != 1 || alerts[0].Source != "timer" {
		t.Fatal(alerts, err)
	}
	count, err := m.DueCount(ctx)
	if err != nil || count != 1 {
		t.Fatal(count, err)
	}
	if _, err := m.Countdown(ctx, core.TimerRequest{Action: "reset", Revision: next.Revision}); err != nil {
		t.Fatal(err)
	}
	alerts, err = m.Alerts(ctx)
	if err != nil || len(alerts) != 0 {
		t.Fatal(alerts, err)
	}
}
