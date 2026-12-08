package storage

import (
	"context"
	"errors"
	"portfolio/internal/core"
	"testing"
	"time"
)

func TestReminderScheduleLifecycle(t *testing.T) {
	ctx := context.Background()
	home := t.TempDir()
	store, owner, err := Open(ctx, home)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { store.Close() }()
	menu := core.NewMenu(owner, store)
	change := func(in core.ReminderChange, want error) {
		t.Helper()
		if err := menu.ChangeReminder(ctx, in); !errors.Is(err, want) {
			t.Fatalf("%s: got %v want %v", in.Action, err, want)
		}
	}
	list := func() []core.Reminder {
		t.Helper()
		records, err := menu.Reminders(ctx)
		if err != nil {
			t.Fatal(err)
		}
		return records
	}
	notify := func(at time.Time, want int64, count int) {
		t.Helper()
		n, err := menu.NotifyDue(ctx, at)
		if err != nil || n != want {
			t.Fatal(n, err)
		}
		total, err := menu.DueCount(ctx)
		if err != nil || total != count {
			t.Fatal(total, err)
		}
	}
	at := time.Date(2028, 1, 31, 9, 0, 0, 0, time.Local)
	due := at.Unix()
	change(core.ReminderChange{Action: "create", Title: "Inbox"}, nil)
	change(core.ReminderChange{Action: "create", Title: "Bad", Recurrence: "weekly"}, core.ErrReminder)
	change(core.ReminderChange{Action: "create", Title: "Bad", Recurrence: "hourly", Due: &due}, core.ErrReminder)
	change(core.ReminderChange{Action: "create", Title: "  Practice  ", Description: "details", Due: &due, Recurrence: "monthly"}, nil)
	records := list()
	if len(records) != 2 || records[0].Title != "Practice" || records[1].Due != nil {
		t.Fatal(records)
	}
	r := records[0]
	notify(at.Add(-time.Second), 0, 0)
	notify(at, 1, 1)
	notify(at, 0, 1)
	store.Close()
	store, owner, err = Open(ctx, home)
	if err != nil {
		t.Fatal(err)
	}
	menu = core.NewMenu(owner, store)
	notify(at, 0, 1)
	other, err := menu.Create(ctx, "Other")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = menu.Switch(ctx, other.ID); err != nil {
		t.Fatal(err)
	}
	if len(list()) != 0 {
		t.Fatal("foreign reminders visible")
	}
	notify(at, 0, 0)
	action := core.ReminderChange{Action: "complete", ID: r.ID, Revision: r.Revision}
	change(action, core.ErrConflict)
	if _, err = menu.Switch(ctx, owner); err != nil {
		t.Fatal(err)
	}
	change(action, nil)
	change(action, core.ErrConflict)
	notify(at, 0, 0)
	records = list()
	if len(records) != 3 || !records[0].Completed || *records[1].Due != at.AddDate(0, 0, 29).Unix() {
		t.Fatal(records)
	}
	action.Action = "reopen"
	action.Revision++
	change(action, nil)
	notify(at, 1, 1)
	action.Action = "complete"
	action.Revision++
	change(action, nil)
	if len(list()) != 3 {
		t.Fatal("duplicate recurring occurrence")
	}
	successor := records[1]
	edit := core.ReminderChange{Action: "edit", ID: successor.ID, Revision: 1, Title: "Rescheduled", Description: "updated", Due: &due}
	change(edit, nil)
	notify(at, 1, 1)
	edit.Revision++
	edit.Due = nil
	change(edit, nil)
	notify(at, 0, 0)
	if list()[2].Description != "updated" {
		t.Fatal(list())
	}
	del := core.ReminderChange{Action: "delete", ID: successor.ID, Revision: 3}
	change(del, core.ErrReminder)
	del.Confirm = true
	change(del, nil)
	if len(list()) != 2 {
		t.Fatal(list())
	}
	var tombstones int
	if err = store.db.QueryRow("SELECT count(*) FROM reminders WHERE deleted=1 AND title='' AND description='' AND due IS NULL").Scan(&tombstones); err != nil || tombstones != 1 {
		t.Fatal(tombstones, err)
	}
}

func TestScheduleInactiveProfileWithoutSession(t *testing.T) {
	ctx := context.Background()
	s, first, err := Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	due := int64(1)
	if err = s.WriteReminder(ctx, first, core.ReminderChange{Action: "create", Title: "Inactive", Due: &due}); err != nil {
		t.Fatal(err)
	}
	p, err := s.Create(ctx, "Selected")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.Switch(ctx, p.ID); err != nil {
		t.Fatal(err)
	}
	next, n, err := s.ScheduleNext(ctx, "", due)
	if err != nil {
		t.Fatal(err)
	}
	other, m, err := s.ScheduleNext(ctx, next, due)
	if err != nil || other == next || n+m != 1 {
		t.Fatal(next, other, n, m, err)
	}
	next, n, err = s.ScheduleNext(ctx, other, due)
	if err != nil || n != 0 {
		t.Fatal(next, n, err)
	}
	if _, err = s.Read(ctx, p.ID); err != nil {
		t.Fatal("scheduler changed selected profile", err)
	}
}

func TestSharedAcknowledgmentKeepsOccurrenceAndContent(t *testing.T) {
	ctx := context.Background()
	store, id, err := Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	due := int64(1)
	if err = store.WriteReminder(ctx, id, core.ReminderChange{Action: "create", Title: "Shared", Due: &due}); err != nil {
		t.Fatal(err)
	}
	if _, n, e := store.ScheduleNext(ctx, "", due); e != nil || n != 1 {
		t.Fatal(n, e)
	}
	feed, err := store.Alerts(ctx, id)
	if err != nil || len(feed) != 1 || feed[0].Acknowledged || feed[0].Occurrence == "" {
		t.Fatal(feed, err)
	}
	if e := store.AcknowledgeAlert(ctx, id, feed[0].ID, "different"); !errors.Is(e, core.ErrConflict) {
		t.Fatal(e)
	}
	for i := 0; i < 2; i++ {
		if err = store.AcknowledgeAlert(ctx, id, feed[0].ID, feed[0].Occurrence); err != nil {
			t.Fatal(err)
		}
	}
	feed, err = store.Alerts(ctx, id)
	if err != nil || len(feed) != 1 || !feed[0].Acknowledged {
		t.Fatal(feed, err)
	}
	if n, e := store.DueCount(ctx, id); e != nil || n != 0 {
		t.Fatal(n, e)
	}
	if _, n, e := store.ScheduleNext(ctx, "", due); e != nil || n != 0 {
		t.Fatal(n, e)
	}
}
