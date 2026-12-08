package storage

import (
	"context"
	"database/sql"
	"errors"
	"sort"
	"time"

	"portfolio/internal/core"
)

func (s *Store) ListReminders(ctx context.Context, owner string) ([]core.Reminder, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id,title,description,due,recurrence,completed,revision,date_only,coalesce((SELECT notification_time FROM preferences WHERE profile_id=reminders.profile_id),'09:00') FROM reminders WHERE profile_id=? AND deleted=0 ORDER BY due IS NULL,due,title,id`, owner)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []core.Reminder{}
	for rows.Next() {
		var r core.Reminder
		var clock string
		if err := rows.Scan(&r.ID, &r.Title, &r.Description, &r.Due, &r.Recurrence, &r.Completed, &r.Revision, &r.DateOnly, &clock); err != nil {
			return nil, err
		}
		if r.DateOnly != "" {
			n := civilDue(r.DateOnly, clock, time.Local).Unix()
			r.Due = &n
		}
		result = append(result, r)
	}
	sort.SliceStable(result, func(i, j int) bool { a, b := result[i].Due, result[j].Due; return a != nil && (b == nil || *a < *b) })
	return result, rows.Err()
}

func (s *Store) WriteReminder(ctx context.Context, owner string, in core.ReminderChange) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	now := time.Now().UTC().Format(time.RFC3339Nano)
	var clock string
	if err = tx.QueryRowContext(ctx, "SELECT coalesce((SELECT notification_time FROM preferences WHERE profile_id=?),'09:00')", owner).Scan(&clock); err != nil {
		return err
	}
	if in.DateOnly != "" {
		n := civilDue(in.DateOnly, clock, time.Local).Unix()
		in.Due = &n
	}
	const insert = `INSERT INTO reminders(id,profile_id,title,description,due,recurrence,anchor_day,predecessor,created_at,modified_at,date_only) VALUES(?,?,?,?,?,?,?,?,?,?,?)`
	anchor := 0
	if in.Due != nil {
		anchor = time.Unix(*in.Due, 0).Day()
	}
	if in.Action == "create" {
		_, err = tx.ExecContext(ctx, insert, newID(), owner, in.Title, in.Description, in.Due, in.Recurrence, anchor, nil, now, now, in.DateOnly)
		if err != nil {
			return err
		}
		return tx.Commit()
	}
	var previous core.Reminder
	var day int
	err = tx.QueryRowContext(ctx, `SELECT title,description,due,recurrence,completed,anchor_day,date_only FROM reminders WHERE id=? AND profile_id=? AND deleted=0 AND revision=?`, in.ID, owner, in.Revision).Scan(&previous.Title, &previous.Description, &previous.Due, &previous.Recurrence, &previous.Completed, &day, &previous.DateOnly)
	if errors.Is(err, sql.ErrNoRows) {
		return core.ErrConflict
	}
	if err != nil {
		return err
	}
	switch in.Action {
	case "edit":
		// The configured local clock can move an occurrence's effective epoch
		// without changing the consumer's civil-date schedule.
		sameSchedule := previous.DateOnly == in.DateOnly
		if sameSchedule && in.DateOnly == "" {
			sameSchedule = previous.Due == nil && in.Due == nil || previous.Due != nil && in.Due != nil && *previous.Due == *in.Due
		}
		_, err = tx.ExecContext(ctx, `UPDATE reminders SET title=?,description=?,notified=CASE WHEN ? THEN notified ELSE 0 END,anchor_day=CASE WHEN ? THEN anchor_day ELSE ? END,due=?,date_only=?,recurrence=?,modified_at=?,revision=revision+1 WHERE id=?`, in.Title, in.Description, sameSchedule, sameSchedule, anchor, in.Due, in.DateOnly, in.Recurrence, now, in.ID)
	case "complete", "reopen":
		complete := in.Action == "complete"
		if previous.Completed == complete {
			return core.ErrConflict
		}
		if complete && previous.Recurrence != "" {
			due := core.NextOccurrence(time.Unix(*previous.Due, 0), previous.Recurrence, day)
			nextDate := ""
			if previous.DateOnly != "" {
				civil, _ := time.Parse(time.DateOnly, previous.DateOnly)
				nextDate = core.NextOccurrence(civil, previous.Recurrence, day).Format(time.DateOnly)
				if !core.CivilDate(nextDate) {
					return core.ErrReminder
				}
				due = civilDue(nextDate, clock, time.Local)
			}
			if due.Year() > 9999 {
				return core.ErrReminder
			}
			// A reopened occurrence can be completed again without generating a duplicate.
			_, err = tx.ExecContext(ctx, insert+" ON CONFLICT(predecessor) DO NOTHING", newID(), owner, previous.Title, previous.Description, due.Unix(), previous.Recurrence, day, in.ID, now, now, nextDate)
			if err != nil {
				return err
			}
		}
		_, err = tx.ExecContext(ctx, "UPDATE reminders SET completed=?,notified=0,modified_at=?,revision=revision+1 WHERE id=?", complete, now, in.ID)
	case "delete":
		_, err = tx.ExecContext(ctx, `UPDATE reminders SET title='',description='',date_only='',due=NULL,recurrence='',anchor_day=0,notified=0,deleted=1,modified_at=?,revision=revision+1 WHERE id=?`, now, in.ID)
	default:
		return core.ErrReminder
	}
	if err != nil {
		return err
	}
	return tx.Commit()
}
