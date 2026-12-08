package storage

import (
	"context"
	"errors"
	"portfolio/internal/core"
	"testing"
	"time"
)

func TestMixedWorkLifecycleAndScheduler(t *testing.T) {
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
	defer func() { s.Close() }()
	m := core.NewMenu(owner, s)
	p, err := m.CreateProject(ctx, "Work")
	check(err)
	snap, err := m.Projects(ctx)
	check(err)
	scope := core.FocusScope{ProjectID: p.ID, WorkspaceID: snap.Workspaces.Selected, WorkspaceRevision: snap.Workspaces.Revision, EnvironmentRevision: snap.Environment.Revision}
	g, err := m.CreateFocus(ctx, scope, core.FocusCreation{Revision: 1, RequestID: testRequestID, Body: "preserved"})
	check(err)
	d, err := m.FocusDetail(ctx, scope, g.FocusID)
	check(err)
	task := func(in core.ElementChange) {
		t.Helper()
		in.FocusID = g.FocusID
		in.Revision = d.Focus.Revision
		d, err = m.ChangeElements(ctx, scope, in)
		check(err)
	}
	task(core.ElementChange{Action: "create", Type: core.MilestoneType})
	task(core.ElementChange{Action: "create", Type: core.ListType})
	save := func(i int, w core.WorkContent) {
		t.Helper()
		d, err = m.SaveWork(ctx, scope, core.WorkChange{FocusID: g.FocusID, ElementID: d.Elements[i].ID, ContentRevision: d.Elements[i].ContentRevision, Work: &w})
		check(err)
	}
	source := func(cmd core.SourceCommand) core.NativeSource {
		rows, err := m.ChangeSource(ctx, cmd)
		check(err)
		for _, row := range rows {
			if row.Name == cmd.Name {
				return row
			}
		}
		t.Fatal("missing source")
		return core.NativeSource{}
	}
	domain := source(core.SourceCommand{Action: "domain", Name: "Work"})
	entity := source(core.SourceCommand{Action: "entity", Domain: domain.ID, Name: "Client"})
	file := source(core.SourceCommand{Action: "import", Name: "Plan.txt", Data: []byte("keep")})
	date := "2025-01-31"
	ms := core.WorkContent{Title: "Submit", Date: date, Notify: true, References: []string{entity.ID}}
	save(1, ms)
	list := core.WorkContent{Title: "Deliverables", Items: []core.ListItem{{Title: "File", Date: date, Time: "10:00", Recurrence: "monthly", References: []string{file.ID, entity.ID}}}}
	save(2, list)
	mid, lid := d.Elements[1].ID, d.Elements[2].ID
	itemID := d.Elements[2].Work.Items[0].ID
	if _, err = m.ChangeSource(ctx, core.SourceCommand{Action: "delete", ID: file.ID, Revision: file.Revision, Confirm: true}); !errors.Is(err, core.ErrSourceUsed) {
		t.Fatal(err)
	}
	invalid := ms
	invalid.References = []string{file.ID}
	if _, err = m.SaveWork(ctx, scope, core.WorkChange{FocusID: g.FocusID, ElementID: mid, ContentRevision: d.Elements[1].ContentRevision, Work: &invalid}); !errors.Is(err, core.ErrInvalid) {
		t.Fatal(err)
	}

	stale := core.WorkChange{FocusID: g.FocusID, ElementID: lid, ContentRevision: 1, Work: &list}
	if _, err = m.SaveWork(ctx, scope, stale); !errors.Is(err, core.ErrConflict) {
		t.Fatal(err)
	}
	treeRev := int64(0)
	_, err = m.ChangeDirectory(ctx, "skills", core.DirectoryChange{Action: "create", Revision: &treeRev, DirectoryEntry: core.DirectoryEntry{Kind: "milestone", Body: mid}})
	check(err)
	ms.Title = "Renamed"
	save(1, ms)
	milestones, err := m.Milestones(ctx)
	check(err)
	if len(milestones) != 1 || milestones[0].Title != "Renamed" || milestones[0].ElementID != mid {
		t.Fatal(milestones)
	}
	pref, err := s.Preferences(ctx, owner)
	check(err)
	pref.NotificationTime = "08:15"
	_, err = m.SavePreferences(ctx, pref)
	check(err)
	moment := func(h, min int) time.Time { return time.Date(2025, 1, 31, h, min, 0, 0, time.Local) }
	due := moment(7, 0).Unix()
	err = m.ChangeReminder(ctx, core.ReminderChange{Action: "create", Title: "Profile", Due: &due})
	check(err)
	claim := func(at time.Time, want int64) {
		t.Helper()
		n, err := m.NotifyDue(ctx, at)
		if err != nil || n != want {
			t.Fatalf("claim %v: %d want %d: %v", at, n, want, err)
		}
	}
	claim(moment(8, 14), 1)
	claim(moment(8, 15), 1)
	claim(moment(9, 59), 0)
	claim(moment(10, 0), 1)
	claim(moment(10, 0), 0)
	alerts := func(n int) {
		t.Helper()
		rows, err := m.Alerts(ctx)
		check(err)
		count, err := m.DueCount(ctx)
		check(err)
		if len(rows) != n || count != n {
			t.Fatal(rows, count, n)
		}
	}
	alerts(3)
	records, err := m.Reminders(ctx)
	check(err)
	if len(records) != 1 {
		t.Fatal(records)
	}
	policy := core.PolicyRequest{FocusScope: scope, FocusID: g.FocusID}
	pol, err := m.Policy(ctx, policy)
	check(err)
	if !pol.ProjectEnabled || pol.FocusOverride != nil {
		t.Fatal(pol)
	}
	on, off := true, false
	policy.Level = "project"
	policy.Enabled = &off
	policy.Revision = pol.Revision
	pol, err = m.Policy(ctx, policy)
	check(err)
	alerts(1)
	if _, err = m.Policy(ctx, policy); !errors.Is(err, core.ErrConflict) {
		t.Fatal(err)
	}
	policy.Level = "focus"
	policy.Enabled = &on
	policy.Revision = pol.Revision
	pol, err = m.Policy(ctx, policy)
	check(err)
	alerts(3)
	policy.Enabled = nil
	policy.Revision = pol.Revision
	pol, err = m.Policy(ctx, policy)
	check(err)
	alerts(1)
	policy.Level = "project"
	policy.Enabled = &on
	policy.Revision = pol.Revision
	_, err = m.Policy(ctx, policy)
	check(err)
	complete := func(value bool) {
		w := *d.Elements[2].Work
		w.Items = append([]core.ListItem{}, w.Items...)
		w.Items[0].Completed = value
		save(2, w)
	}
	complete(true)
	if len(d.Elements[2].Work.Items) != 2 || d.Elements[2].Work.Items[1].Date != "2025-02-28" {
		t.Fatal(d.Elements[2].Work)
	}
	complete(false)
	claim(moment(10, 1), 0)
	complete(true)
	if len(d.Elements[2].Work.Items) != 2 {
		t.Fatal("repeated successor")
	}
	w := *d.Elements[2].Work
	w.Items[1].Completed = true
	save(2, w)
	if d.Elements[2].Work.Items[2].Date != "2025-03-31" {
		t.Fatal("lost recurrence anchor")
	}
	task(core.ElementChange{Action: "group", IDs: []string{mid, lid}})
	task(core.ElementChange{Action: "move", IDs: []string{mid}, DX: 30})
	task(core.ElementChange{Action: "lock", IDs: []string{lid}})
	if _, err = m.SaveWork(ctx, scope, core.WorkChange{FocusID: g.FocusID, ElementID: mid, ContentRevision: d.Elements[1].ContentRevision, Work: &ms}); !errors.Is(err, core.ErrFocus) {
		t.Fatal(err)
	}
	task(core.ElementChange{Action: "unlock", IDs: []string{mid}})
	task(core.ElementChange{Action: "duplicate", IDs: []string{mid}})
	if len(d.Elements) != 5 || d.Elements[4].Work.Items[0].ID == itemID || d.Elements[3].GroupID == d.Elements[1].GroupID {
		t.Fatal("invalid mixed duplicate")
	}
	task(core.ElementChange{Action: "delete", IDs: []string{d.Elements[4].ID}, ConfirmedCount: 2})
	check(s.Close())
	s, owner, err = Open(ctx, home)
	check(err)
	m = core.NewMenu(owner, s)
	alerts(2)
	claim(moment(10, 2), 0)
	snap, err = m.Projects(ctx)
	check(err)
	other, err := m.Create(ctx, "Separate")
	check(err)
	_, err = m.Switch(ctx, other.ID)
	check(err)
	alerts(0)
	different, err := m.Milestones(ctx)
	check(err)
	if len(different) != 0 {
		t.Fatal("foreign milestone")
	}
	foreign := core.WorkNavigation{Target: milestones[0].WorkTarget}
	snap, err = m.Projects(ctx)
	check(err)
	foreign.Origin = snap.Environment
	if _, err = m.NavigateWork(ctx, foreign); !errors.Is(err, core.ErrFocusMissing) {
		t.Fatal(err)
	}
	_, err = m.Switch(ctx, owner)
	check(err)
	snap, err = m.Projects(ctx)
	check(err)
	nav := core.WorkNavigation{Target: milestones[0].WorkTarget, Origin: snap.Environment}
	env, err := m.NavigateWork(ctx, nav)
	check(err)
	scope.EnvironmentRevision = env.Revision
	d, err = m.FocusDetail(ctx, scope, g.FocusID)
	check(err)
	if d.Elements[0].Body != "preserved" || d.Elements[2].Work.Items[0].ID != itemID {
		t.Fatal("restart")
	}
	nav.Origin = env
	nav.WorkspaceRevision = scope.WorkspaceRevision
	nav.Confirmed = true
	nav.Target.ElementID = lid
	nav.Target.ItemID = "missing"
	if _, err = m.NavigateWork(ctx, nav); !errors.Is(err, core.ErrFocusMissing) {
		t.Fatal(err)
	}
	nav.Target.ItemID = itemID
	env, err = m.NavigateWork(ctx, nav)
	check(err)
	scope.EnvironmentRevision = env.Revision
	_, err = m.ChangeFocus(ctx, scope, core.FocusChange{Action: "delete", FocusID: g.FocusID, Revision: d.Focus.Revision, Confirmation: d.Focus.ID, ElementCount: 3, CompositionRevision: d.Revision})
	check(err)
	alerts(1)
	data, err := m.ReadManagedFile(ctx, file.ID)
	check(err)
	if string(data.Data) != "keep" {
		t.Fatal("shared file lost")
	}
	msRows, err := m.Milestones(ctx)
	check(err)
	if len(msRows) != 0 {
		t.Fatal(msRows)
	}
	tree, err := m.Directory(ctx, "skills")
	check(err)
	if len(tree.Entries) != 1 || tree.Entries[0].Body != mid || tree.Entries[0].Kind != "milestone" {
		t.Fatal(tree)
	}
}

func TestCivilNotificationDST(t *testing.T) {
	z, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ date, clock, utc string }{{"2025-03-09", "02:30", "2025-03-09T07:00:00Z"}, {"2025-11-02", "01:30", "2025-11-02T05:30:00Z"}} {
		if got := civilDue(tc.date, tc.clock, z).UTC().Format(time.RFC3339); got != tc.utc {
			t.Fatalf("got %s want %s", got, tc.utc)
		}
	}
}

func TestDateOnlyProfileReminderTracksSettings(t *testing.T) {
	ctx := context.Background()
	s, id, err := Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	m := core.NewMenu(id, s)
	date := "2028-01-31"
	clock := func(h int) int64 { return time.Date(2028, 1, 31, h, 0, 0, 0, time.Local).Unix() }
	epoch := clock(9)
	for _, change := range []core.ReminderChange{{Action: "create", Title: "Civil", DateOnly: date, Recurrence: "monthly"}, {Action: "create", Title: "Absolute", Due: &epoch}} {
		if err = m.ChangeReminder(ctx, change); err != nil {
			t.Fatal(err)
		}
	}
	prefs, err := s.Preferences(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	prefs.NotificationTime = "14:00"
	if _, err = m.SavePreferences(ctx, prefs); err != nil {
		t.Fatal(err)
	}
	rows, err := m.Reminders(ctx)
	if err != nil || len(rows) != 2 || rows[0].Title != "Absolute" || *rows[1].Due != clock(14) {
		t.Fatal(rows, err)
	}
	for _, tc := range []struct {
		h int
		n int64
	}{{9, 1}, {13, 0}, {14, 1}, {14, 0}} {
		n, err := s.NotifyDue(ctx, id, clock(tc.h))
		if err != nil || n != tc.n {
			t.Fatal(n, err)
		}
	}
	prefs, err = s.Preferences(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	prefs.NotificationTime = "15:00"
	if _, err = m.SavePreferences(ctx, prefs); err != nil {
		t.Fatal(err)
	}
	if err = m.ChangeReminder(ctx, core.ReminderChange{Action: "edit", ID: rows[1].ID, Revision: 1, Title: "Renamed", DateOnly: date, Recurrence: "monthly"}); err != nil {
		t.Fatal(err)
	}
	if count, err := s.NotifyDue(ctx, id, clock(16)); err != nil || count != 0 {
		t.Fatal("redelivered date-only reminder", count, err)
	}
	if err = m.ChangeReminder(ctx, core.ReminderChange{Action: "complete", ID: rows[1].ID, Revision: 2}); err != nil {
		t.Fatal(err)
	}
	rows, err = m.Reminders(ctx)
	if err != nil || len(rows) != 3 || rows[2].DateOnly != "2028-02-29" {
		t.Fatal(rows, err)
	}
}

func TestWorkMigrationAtomicRetry(t *testing.T) {
	ctx := context.Background()
	s, owner, err := Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	m := core.NewMenu(owner, s)
	p, err := m.CreateProject(ctx, "Retained")
	if err != nil {
		t.Fatal(err)
	}
	_, err = s.db.Exec(dropWorkspaceInkForLegacyFixture + `DROP TABLE work_schedule; DROP TABLE work_delivery;DROP TABLE work_occurrences;DROP TABLE media_pending;DROP TABLE profile_delivery;DROP TABLE structured_children;DROP TABLE element_work;
 DELETE FROM element_types WHERE type<>'wb08.text';ALTER TABLE preferences DROP COLUMN notification_time;ALTER TABLE projects DROP COLUMN notifications;
 ALTER TABLE projects DROP COLUMN notification_revision;ALTER TABLE focuses DROP COLUMN notifications;ALTER TABLE directory_entries DROP COLUMN milestone_id;
 ALTER TABLE reminders DROP COLUMN date_only; PRAGMA user_version=14; CREATE TABLE work_delivery(collision TEXT);`)
	if err != nil {
		t.Fatal(err)
	}
	if initialize(ctx, s.db, owner, "", false) == nil {
		t.Fatal("expected migration collision")
	}
	var version, count int
	if err = s.db.QueryRow("PRAGMA user_version").Scan(&version); err != nil || version != 14 {
		t.Fatal(err, version)
	}
	if err = s.db.QueryRow("SELECT count(*) FROM element_types").Scan(&count); err != nil || count != 1 {
		t.Fatal(err, count)
	}
	if _, err = s.db.Exec("DROP TABLE work_delivery"); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if err = initialize(ctx, s.db, owner, "", false); err != nil {
			t.Fatal(err)
		}
	}
	live, err := s.ReadProject(ctx, owner, p.ID)
	if err != nil || live != p {
		t.Fatal(live, err)
	}
}

func TestProjectAlertActivationAndDeletionAcrossProjects(t *testing.T) {
	ctx := context.Background()
	s, owner, err := Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	m := core.NewMenu(owner, s)
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	p, err := m.CreateProject(ctx, "Origin")
	check(err)
	snap, err := m.Projects(ctx)
	check(err)
	scope := core.FocusScope{ProjectID: p.ID, WorkspaceID: snap.Workspaces.Selected, WorkspaceRevision: snap.Workspaces.Revision, EnvironmentRevision: snap.Environment.Revision}
	genesis, err := m.CreateFocus(ctx, scope, core.FocusCreation{Revision: 1, RequestID: testRequestID})
	check(err)
	d, err := m.ChangeElements(ctx, scope, core.ElementChange{FocusID: genesis.FocusID, Revision: 1, Action: "create", Type: core.ListType})
	check(err)
	work := core.WorkContent{Title: "List", Items: []core.ListItem{{Title: "due", Date: "2001-02-01"}}}
	d, err = m.SaveWork(ctx, scope, core.WorkChange{FocusID: genesis.FocusID, ElementID: d.Elements[1].ID, ContentRevision: 1, Work: &work})
	check(err)
	_, err = m.NotifyDue(ctx, time.Now())
	check(err)
	alerts, err := m.Alerts(ctx)
	check(err)
	if len(alerts) != 1 || alerts[0].Target.ItemID != d.Elements[1].Work.Items[0].ID {
		t.Fatal(alerts)
	}
	next, err := m.ChangeWorkspace(ctx, core.WorkspaceChange{Action: "create", Name: "Other Workspace", ProjectID: p.ID, EnvironmentRevision: &scope.EnvironmentRevision, Revision: scope.WorkspaceRevision})
	check(err)
	if next.Selected == scope.WorkspaceID {
		t.Fatal("expected other workspace")
	}
	_, err = m.ReturnFromProject(ctx, p.ID, scope.EnvironmentRevision, false)
	check(err)
	pending, err := m.CreateProject(ctx, "Unfinished")
	check(err)
	snap, err = m.Projects(ctx)
	check(err)
	nav := core.WorkNavigation{Origin: snap.Environment, WorkspaceRevision: snap.Workspaces.Revision, Target: *alerts[0].Target, Confirmed: true}
	if _, err = m.NavigateWork(ctx, nav); !errors.Is(err, core.ErrConflict) {
		t.Fatal("silent discard", err)
	}
	nav.Discard = true
	good := nav.Target
	nav.Target.ItemID = genesis.ElementID
	if _, err = m.NavigateWork(ctx, nav); !errors.Is(err, core.ErrFocusMissing) {
		t.Fatal(err)
	}
	if _, err = s.ReadProject(ctx, owner, pending.ID); err != nil {
		t.Fatal("stale target discarded pending Project", err)
	}
	nav.Target = good
	env, err := m.NavigateWork(ctx, nav)
	check(err)
	snap, err = m.Projects(ctx)
	check(err)
	if snap.Workspaces.Selected != scope.WorkspaceID || env.ProjectID != p.ID {
		t.Fatal(snap)
	}
	_, err = m.ReturnFromProject(ctx, p.ID, env.Revision, false)
	check(err)
	check(m.DeleteProject(ctx, p.ID, p.Name, snap.ActiveProject.Revision))
	alerts, err = m.Alerts(ctx)
	check(err)
	if len(alerts) != 0 {
		t.Fatal(alerts)
	}
}
