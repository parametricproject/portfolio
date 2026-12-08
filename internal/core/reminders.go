package core

import (
	"context"
	"errors"
	"strings"
	"time"
)

type Reminder struct {
	DateOnly    string `json:"dateOnly,omitempty"`
	ID          string `json:"id"`
	Title       string `json:"title"`
	Description string `json:"description"`
	Due         *int64 `json:"due"`
	Recurrence  string `json:"recurrence"`
	Completed   bool   `json:"completed"`
	Revision    int64  `json:"revision"`
}

type ReminderChange struct {
	DateOnly    string `json:"dateOnly,omitempty"`
	Action      string `json:"action"`
	ID          string `json:"id"`
	Revision    int64  `json:"revision"`
	Title       string `json:"title"`
	Description string `json:"description"`
	Due         *int64 `json:"due"`
	Recurrence  string `json:"recurrence"`
	Confirm     bool   `json:"confirm"`
}

type Reminders interface {
	ListReminders(context.Context, string) ([]Reminder, error)
	WriteReminder(context.Context, string, ReminderChange) error
	NotifyDue(context.Context, string, int64) (int64, error)
	ScheduleNext(context.Context, string, int64) (string, int64, error)
	DueCount(context.Context, string) (int, error)
}

var ErrReminder = errors.New("invalid reminder")

func (m *Menu) Reminders(ctx context.Context) ([]Reminder, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.profiles.ListReminders(ctx, m.active)
}
func (m *Menu) ChangeReminder(ctx context.Context, in ReminderChange) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if in.Action == "create" {
		if in.ID != "" || in.Revision != 0 {
			return ErrReminder
		}
	} else if in.ID == "" || in.Revision < 1 {
		return ErrReminder
	}
	switch in.Action {
	case "create", "edit":
		title, err := profileName(in.Title)
		if err != nil || len(in.Description) > 8192 || strings.ContainsRune(in.Description, 0) {
			return ErrReminder
		}
		in.Title = title
		if in.DateOnly != "" && (in.Due != nil || !CivilDate(in.DateOnly)) {
			return ErrReminder
		}
		if in.Due != nil {
			year := time.Unix(*in.Due, 0).UTC().Year()
			if year < 1 || year > 9999 {
				return ErrReminder
			}
		}
		switch in.Recurrence {
		case "":
		case "daily", "weekly", "monthly", "yearly":
			if in.Due == nil && in.DateOnly == "" {
				return ErrReminder
			}
		default:
			return ErrReminder
		}
	case "delete":
		if !in.Confirm {
			return ErrReminder
		}
	case "complete", "reopen":
	default:
		return ErrReminder
	}
	return m.profiles.WriteReminder(ctx, m.active, in)
}

func (m *Menu) NotifyDue(ctx context.Context, now time.Time) (int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.profiles.NotifyDue(ctx, m.active, now.Unix())
}
func (m *Menu) DueCount(ctx context.Context) (int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.profiles.DueCount(ctx, m.active)
}

// RunScheduler checks one ready profile per tick in stable registry order.
// Notification delivery belongs to the caller; claims survive process restarts.
func (m *Menu) RunScheduler(ctx context.Context, notify func(int64, error)) {
	Schedule(ctx, func(after string, now int64) (string, int64, error) {
		m.mu.Lock()
		defer m.mu.Unlock()
		return m.profiles.ScheduleNext(ctx, after, now)
	}, notify)
}

func Schedule(ctx context.Context, nextProfile func(string, int64) (string, int64, error), notify func(int64, error)) {
	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()
	var cursor string
	for ctx.Err() == nil {
		next, count, err := nextProfile(cursor, time.Now().Unix())
		cursor = next
		if ctx.Err() == nil && (err != nil || count > 0) {
			notify(count, err)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// NextOccurrence advances one civil interval in the local timezone. Retain the
// original day across short months (Jan 31 -> Feb 28 -> Mar 31).
func NextOccurrence(due time.Time, recurrence string, anchor int) time.Time {
	switch recurrence {
	case "daily":
		return due.AddDate(0, 0, 1)
	case "weekly":
		return due.AddDate(0, 0, 7)
	case "monthly", "yearly":
		year, month, _ := due.Date()
		if recurrence == "monthly" {
			month++
		} else {
			year++
		}
		last := time.Date(year, month+1, 0, 12, 0, 0, 0, due.Location()).Day()
		return time.Date(year, month, min(anchor, last), due.Hour(), due.Minute(), due.Second(), 0, due.Location())
	}
	return time.Time{}
}
