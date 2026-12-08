package storage

import (
	"context"
	"database/sql"
	"portfolio/internal/core"
	"time"
)

// Try both UTC offsets surrounding this civil day. In a DST gap, select the
// first representable minute after the missing wall time.
func civilDue(date, clock string, zone *time.Location) time.Time {
	civil, err := time.Parse("2006-01-02 15:04", date+" "+clock)
	if err != nil {
		return time.Time{}
	}
	_, before := civil.Add(-36 * time.Hour).In(zone).Zone()
	_, after := civil.Add(36 * time.Hour).In(zone).Zone()
	for i := 0; i <= 1440; i++ {
		var earliest time.Time
		for _, offset := range []int{before, after} {
			candidate := civil.Add(-time.Duration(offset) * time.Second)
			_, actual := candidate.In(zone).Zone()
			if actual == offset && (earliest.IsZero() || candidate.Before(earliest)) {
				earliest = candidate
			}
		}
		if !earliest.IsZero() {
			return earliest
		}
		civil = civil.Add(time.Minute)
	}
	return time.Time{}
}

const scheduleJoin = workParents + " JOIN work_schedule a ON a.element_id=e.id "
const enabled = " AND coalesce(f.notifications,p.notifications)=1 "

func (s *Store) NotifyDue(ctx context.Context, owner string, now int64) (int64, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	// Recompute the due instant of eligible civil-date profile reminders in the
	// current zone and profile time before sharing the existing atomic claim.
	localDate := time.Unix(now, 0).Local().Format(time.DateOnly)
	profileRows, err := tx.QueryContext(ctx, "SELECT r.id,r.date_only,coalesce(p.notification_time,'09:00'),r.due FROM reminders r LEFT JOIN preferences p ON p.profile_id=r.profile_id WHERE r.profile_id=? AND r.date_only<>'' AND r.date_only<=? AND r.notified=0 AND r.deleted=0 AND r.completed=0", owner, localDate)
	if err != nil {
		return 0, err
	}
	updated := map[string]int64{}
	for profileRows.Next() {
		var id, date, clock string
		var stored int64
		if err = profileRows.Scan(&id, &date, &clock, &stored); err != nil {
			profileRows.Close()
			return 0, err
		}
		if n := civilDue(date, clock, time.Local).Unix(); n != stored {
			updated[id] = n
		}
	}
	if err = profileRows.Err(); err != nil {
		profileRows.Close()
		return 0, err
	}
	profileRows.Close()
	for id, due := range updated {
		if _, err = tx.ExecContext(ctx, "UPDATE reminders SET due=? WHERE id=?", due, id); err != nil {
			return 0, err
		}
	}
	// Keep an occurrence receipt after completion or deletion clears the visible alert.
	if _, err = tx.ExecContext(ctx, `INSERT OR IGNORE INTO profile_delivery
 SELECT id,CASE WHEN date_only<>'' THEN date_only ELSE CAST(due AS TEXT) END FROM reminders
 WHERE profile_id=? AND deleted=0 AND completed=0 AND notified=0 AND (date_only='' OR date_only<=?) AND due<=?`, owner, localDate, now); err != nil {
		return 0, err
	}
	res, err := tx.ExecContext(ctx, `UPDATE reminders SET notified=1 WHERE profile_id=? AND deleted=0 AND completed=0 AND notified=0 AND (date_only='' OR date_only<=?) AND due<=?`, owner, localDate, now)
	if err != nil {
		return 0, err
	}
	count, err := res.RowsAffected()
	if err != nil {
		return 0, err
	}
	res, err = tx.ExecContext(ctx, "INSERT OR IGNORE INTO countdown_delivery SELECT run_id FROM countdown WHERE state='running' AND deadline<=? AND EXISTS(SELECT 1 FROM profile WHERE id=?) UNION ALL SELECT run_id FROM countdown_pending WHERE EXISTS(SELECT 1 FROM profile WHERE id=?)", now, owner, owner)
	if err != nil {
		return 0, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return 0, err
	}
	_, err = tx.ExecContext(ctx, "UPDATE countdown SET state='completed',deadline=0,revision=revision+1 WHERE state='running' AND deadline<=? AND EXISTS(SELECT 1 FROM profile WHERE id=?)", now, owner)
	if err != nil {
		return 0, err
	}
	count += n
	rows, err := tx.QueryContext(ctx, `SELECT a.element_id,a.item_id,a.date,a.time,coalesce(pr.notification_time,'09:00')`+scheduleJoin+" LEFT JOIN preferences pr ON pr.profile_id=p.profile_id WHERE "+liveParents+enabled+" AND a.notified=0 AND a.date<=?", owner, time.Unix(now, 0).Local().Format(time.DateOnly))
	if err != nil {
		return 0, err
	}
	type claim struct{ id, item, date, clock string }
	var due []claim
	for rows.Next() {
		var c claim
		var fallback string
		if err = rows.Scan(&c.id, &c.item, &c.date, &c.clock, &fallback); err != nil {
			rows.Close()
			return 0, err
		}
		clock := c.clock
		if clock == "" {
			clock = fallback
		}
		if civilDue(c.date, clock, time.Local).Unix() <= now {
			due = append(due, c)
		}
	}
	if err = rows.Err(); err != nil {
		rows.Close()
		return 0, err
	}
	rows.Close()
	for _, c := range due {
		res, err = tx.ExecContext(ctx, "INSERT OR IGNORE INTO work_delivery VALUES(?,?,?,?)", c.id, c.item, c.date, c.clock)
		if err != nil {
			return 0, err
		}
		n, err := res.RowsAffected()
		if err != nil {
			return 0, err
		}
		count += n
		if _, err = tx.ExecContext(ctx, "UPDATE work_schedule SET notified=1 WHERE element_id=? AND item_id=?", c.id, c.item); err != nil {
			return 0, err
		}
	}
	return count, tx.Commit()
}

// A completed run can be superseded before the first scheduler poll.
const timerFeed = `SELECT run_id FROM countdown WHERE state='completed' UNION SELECT p.run_id FROM countdown_pending p JOIN countdown_delivery d ON p.run_id=d.run_id`

const alertFeed = `WITH feed(id,source,title,project_name,project_id,workspace_id,focus_id,element_id,item_id,occurrence) AS (
 SELECT id,'profile',title,'','','','','','',CASE WHEN date_only<>'' THEN date_only ELSE CAST(due AS TEXT) END FROM reminders WHERE profile_id=? AND deleted=0 AND completed=0 AND notified=1
 UNION ALL SELECT 'timer-'||run_id,'timer','Timer completed','','','','','','',run_id FROM (` + timerFeed + `) WHERE EXISTS(SELECT 1 FROM profile WHERE id=?)
 UNION ALL SELECT CASE WHEN a.item_id='' THEN e.id ELSE a.item_id END,CASE WHEN a.item_id='' THEN 'milestone' ELSE 'list' END,
 CASE WHEN a.item_id='' THEN json_extract(b.payload,'$.title') ELSE (SELECT json_extract(j.value,'$.title') FROM json_each(b.payload,'$.items') j WHERE json_extract(j.value,'$.id')=a.item_id) END,
 p.name,p.id,w.id,f.id,e.id,a.item_id,e.id||'/'||a.date||'/'||a.time` + scheduleJoin + "WHERE " + liveParents + enabled + " AND a.notified=1) "

func (s *Store) AcknowledgeAlert(ctx context.Context, owner, id, occurrence string) error {
	res, err := s.db.ExecContext(ctx, alertFeed+"INSERT INTO alert_ack SELECT id,occurrence FROM feed WHERE id=? AND occurrence=? ON CONFLICT(id,occurrence) DO UPDATE SET occurrence=excluded.occurrence", owner, owner, owner, id, occurrence)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err == nil && n != 1 {
		return core.ErrConflict
	}
	return err
}
func (s *Store) DueCount(ctx context.Context, owner string) (int, error) {
	var n int
	err := s.db.QueryRowContext(ctx, alertFeed+"SELECT count(*) FROM feed LEFT JOIN alert_ack a USING(id,occurrence) WHERE a.id IS NULL", owner, owner, owner).Scan(&n)
	return n, err
}
func (s *Store) Alerts(ctx context.Context, owner string) ([]core.Alert, error) {
	out := []core.Alert{}
	rows, err := s.db.QueryContext(ctx, alertFeed+"SELECT feed.*,a.id IS NOT NULL FROM feed LEFT JOIN alert_ack a USING(id,occurrence) ORDER BY source,title,feed.id", owner, owner, owner)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var a core.Alert
		var t core.WorkTarget
		if err = rows.Scan(&a.ID, &a.Source, &a.Title, &a.ProjectName, &t.ProjectID, &t.WorkspaceID, &t.FocusID, &t.ElementID, &t.ItemID, &a.Occurrence, &a.Acknowledged); err != nil {
			return nil, err
		}
		if a.Source != "profile" && a.Source != "timer" {
			a.Target = &t
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// ScheduleNext advances even if a selected database is damaged. The menu
// serializes this call with profile replacement and standalone requests.
func (s *Store) ScheduleNext(ctx context.Context, after string, now int64) (string, int64, error) {
	return s.ScheduleEligible(ctx, after, now, nil)
}
func (s *Store) ScheduleEligible(ctx context.Context, after string, now int64, frozen map[string]bool) (string, int64, error) {
	var id string
	var active bool
	err := s.reg.QueryRowContext(ctx, "SELECT id,active FROM profiles WHERE state='ready' ORDER BY (id<=?), id LIMIT 1", after).Scan(&id, &active)
	if err != nil {
		return after, 0, err
	}
	if frozen[id] {
		return id, 0, nil
	}
	var db *sql.DB
	if active {
		db = s.db
	} else {
		db, err = s.profileDB(ctx, id, "", false)
		if err != nil {
			return id, 0, err
		}
		defer db.Close()
	}
	scoped := Store{db: db}
	count, err := scoped.NotifyDue(ctx, id, now)
	return id, count, err
}
