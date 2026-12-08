package storage

import (
	"context"
	"time"

	"portfolio/internal/core"
)

func (s *Store) Countdown(ctx context.Context, owner string, q core.TimerRequest) (core.Timer, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return core.Timer{}, err
	}
	defer tx.Rollback()
	if err := verifyOwner(ctx, tx, owner); err != nil {
		return core.Timer{}, err
	}
	var runID string
	var current core.Timer
	err = tx.QueryRowContext(ctx, "SELECT state,revision,remaining,deadline,run_id FROM countdown WHERE singleton=1").Scan(&current.State, &current.Revision, &current.RemainingSeconds, &current.Deadline, &runID)
	if err != nil {
		return current, err
	}
	now := time.Now().Unix()
	expiredBeforePoll := false
	if current.State == "running" {
		current.RemainingSeconds = max(int64(0), current.Deadline-now)
		if current.RemainingSeconds == 0 {
			expiredBeforePoll = true
			current.State = "completed"
			current.Deadline = 0
		}
	}
	if q.Action == "read" {
		return current, nil
	}
	if q.Revision != current.Revision {
		return core.Timer{}, core.ErrConflict
	}
	if q.Action == "start" || q.Action == "reset" {
		if _, err := tx.ExecContext(ctx, "DELETE FROM countdown_pending WHERE run_id IN (SELECT run_id FROM countdown_delivery)"); err != nil {
			return core.Timer{}, err
		}
	}
	if expiredBeforePoll {
		if _, err := tx.ExecContext(ctx, "INSERT OR IGNORE INTO countdown_pending SELECT ? WHERE NOT EXISTS(SELECT 1 FROM countdown_delivery WHERE run_id=?)", runID, runID); err != nil {
			return core.Timer{}, err
		}
	}
	switch q.Action {
	case "start":
		if current.State != "idle" && current.State != "completed" {
			return core.Timer{}, core.ErrConflict
		}
		current.State = "running"
		runID = newID()
		current.RemainingSeconds = q.Seconds
		current.Deadline = now + q.Seconds
	case "pause":
		if current.State != "running" {
			return core.Timer{}, core.ErrConflict
		}
		current.State = "paused"
		current.Deadline = 0
	case "resume":
		if current.State != "paused" {
			return core.Timer{}, core.ErrConflict
		}
		current.State = "running"
		current.Deadline = now + current.RemainingSeconds
	case "reset":
		runID = ""
		current.State = "idle"
		current.Deadline = 0
		current.RemainingSeconds = 0
	default:
		return core.Timer{}, core.ErrInvalid
	}
	remaining := int64(0)
	if current.State == "paused" {
		remaining = current.RemainingSeconds
	}
	current.Revision++
	if _, err := tx.ExecContext(ctx, "UPDATE countdown SET state=?,revision=?,deadline=?,remaining=?,run_id=? WHERE singleton=1", current.State, current.Revision, current.Deadline, remaining, runID); err != nil {
		return core.Timer{}, err
	}
	return current, tx.Commit()
}
