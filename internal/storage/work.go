package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"portfolio/internal/core"
	"strings"
	"time"
	"unicode"
)

func validTitle(s string) bool {
	return strings.TrimSpace(s) != "" && len(s) <= 320 && strings.IndexFunc(s, unicode.IsControl) < 0
}
func (c *compositionTx) createWork(e core.Element) error {
	w := core.WorkContent{Title: "Milestone", References: []string{}, Items: []core.ListItem{}}
	if e.Type == core.ListType {
		w.Title = "List"
	}
	if e.Work != nil {
		w = *e.Work
		w.Items = append([]core.ListItem{}, e.Work.Items...)
		for i := range w.Items {
			w.Items[i].ID = newID()
		}
	}
	if _, err := c.tx.ExecContext(c.ctx, "INSERT INTO element_work VALUES(?,'{}')", e.ID); err != nil {
		return err
	}
	return c.persistWork(e.ID, e.Type, &w, e.Work != nil)
}
func (c *compositionTx) persistWork(id, kind string, w *core.WorkContent, clone bool) error {
	if !validTitle(w.Title) || w.Date != "" && !core.CivilDate(w.Date) {
		return core.ErrFocus
	}
	if kind == core.MilestoneType && (len(w.Items) > 0 || w.Notify && w.Date == "") || kind == core.ListType && (w.Date != "" || w.Notify || w.Completed || len(w.References) > 0) {
		return core.ErrFocus
	}
	refs := map[string]bool{}
	addRefs := func(ids []string) error {
		for _, key := range ids {
			if refs[key] {
				continue
			}
			var k string
			var deleted, retained bool
			err := c.tx.QueryRowContext(c.ctx, "SELECT kind,deleted,EXISTS(SELECT 1 FROM element_references WHERE element_id=? AND source_id=?) FROM native_sources WHERE id=?", id, key, key).Scan(&k, &deleted, &retained)
			if errors.Is(err, sql.ErrNoRows) {
				return core.ErrInvalid
			}
			if err != nil {
				return err
			}
			if k != "entity" && !(kind == core.ListType && k == "file") || deleted && !retained && !clone {
				return core.ErrInvalid
			}
			refs[key] = true
		}
		return nil
	}
	if err := addRefs(w.References); err != nil {
		return err
	}
	// Mark removed or disabled schedules by reconciling the previous keys.
	rows, err := c.tx.QueryContext(c.ctx, "SELECT item_id FROM work_schedule WHERE element_id=?", id)
	if err != nil {
		return err
	}
	obsolete := map[string]bool{}
	for rows.Next() {
		var key string
		if err = rows.Scan(&key); err != nil {
			rows.Close()
			return err
		}
		obsolete[key] = true
	}
	if err = rows.Err(); err != nil {
		rows.Close()
		return err
	}
	rows.Close()
	schedule := func(key, date, clock string) error {
		delete(obsolete, key)
		_, err := c.tx.ExecContext(c.ctx, `INSERT INTO work_schedule(element_id,item_id,date,time) VALUES(?,?,?,?) ON CONFLICT(element_id,item_id) DO UPDATE SET notified=CASE WHEN date=excluded.date AND time=excluded.time THEN notified ELSE 0 END,date=excluded.date,time=excluded.time`, id, key, date, clock)
		return err
	}
	if w.Notify && !w.Completed {
		if err = schedule("", w.Date, ""); err != nil {
			return err
		}
	}
	for _, item := range w.Items {
		if !validTitle(item.Title) || item.Date != "" && !core.CivilDate(item.Date) || item.Time != "" && (!core.ClockValid(item.Time) || item.Date == "") {
			return core.ErrFocus
		}
		switch item.Recurrence {
		case "":
		case "daily", "weekly", "monthly", "yearly":
			if item.Date == "" {
				return core.ErrFocus
			}
		default:
			return core.ErrFocus
		}
		if err = addRefs(item.References); err != nil {
			return err
		}
		if !item.Completed && item.Date != "" {
			if err = schedule(item.ID, item.Date, item.Time); err != nil {
				return err
			}
		}
	}
	for key := range obsolete {
		if _, err = c.tx.ExecContext(c.ctx, "DELETE FROM work_schedule WHERE element_id=? AND item_id=?", id, key); err != nil {
			return err
		}
	}
	if _, err = c.tx.ExecContext(c.ctx, "DELETE FROM element_references WHERE element_id=?", id); err != nil {
		return err
	}
	for key := range refs {
		if _, err = c.tx.ExecContext(c.ctx, "INSERT INTO element_references VALUES(?,?)", id, key); err != nil {
			return err
		}
	}
	if w.Items == nil {
		w.Items = []core.ListItem{}
	}
	if w.References == nil {
		w.References = []string{}
	}
	for i := range w.Items {
		if w.Items[i].References == nil {
			w.Items[i].References = []string{}
		}
	}
	data, err := json.Marshal(w)
	if err != nil {
		return err
	}
	_, err = c.tx.ExecContext(c.ctx, "UPDATE element_work SET payload=? WHERE id=?", string(data), id)
	return err
}

// Only an unpersisted scratch row may disappear on save. Clearing the
// title of an existing row must never turn a content edit into deletion.
func unusedListRow(item core.ListItem) bool {
	return item.ID == "" && item.Title == "" && !item.Completed && item.Date == "" && item.Time == "" && item.Recurrence == "" && len(item.References) == 0
}

func (c *compositionTx) reconcileItems(id string, w, old *core.WorkContent) error {
	previous := map[string]core.ListItem{}
	for _, i := range old.Items {
		previous[i.ID] = i
	}
	for i := range w.Items {
		item := &w.Items[i]
		prior, exists := previous[item.ID]
		if item.ID == "" {
			item.ID = newID()
		} else if !exists {
			return core.ErrFocus
		}
		delete(previous, item.ID)
		if item.Date == "" {
			continue
		}
		day, err := time.Parse(time.DateOnly, item.Date)
		if err != nil {
			return core.ErrFocus
		}
		anchor := day.Day()
		_, err = c.tx.ExecContext(c.ctx, `INSERT INTO work_occurrences(element_id,item_id,anchor) VALUES(?,?,?) ON CONFLICT(element_id,item_id) DO UPDATE SET anchor=CASE WHEN ?<>? THEN excluded.anchor ELSE anchor END`, id, item.ID, anchor, item.Date, prior.Date)
		if err != nil {
			return err
		}
		if !item.Completed || prior.Completed || item.Recurrence == "" {
			continue
		}
		err = c.tx.QueryRowContext(c.ctx, "UPDATE work_occurrences SET advanced=1 WHERE element_id=? AND item_id=? AND advanced=0 RETURNING anchor", id, item.ID).Scan(&anchor)
		if errors.Is(err, sql.ErrNoRows) {
			continue
		}
		if err != nil {
			return err
		}
		next := *item
		d := core.NextOccurrence(day, next.Recurrence, anchor)
		if d.Year() < 1 || d.Year() > 9999 {
			return core.ErrFocus
		}
		next.ID = newID()
		next.Completed = false
		next.Date = d.Format(time.DateOnly)
		w.Items = append(w.Items, next)
		if _, err = c.tx.ExecContext(c.ctx, "INSERT INTO work_occurrences(element_id,item_id,anchor) VALUES(?,?,?)", id, next.ID, anchor); err != nil {
			return err
		}
	}
	for removed := range previous {
		if _, err := c.tx.ExecContext(c.ctx, "DELETE FROM work_occurrences WHERE element_id=? AND item_id=?", id, removed); err != nil {
			return err
		}
	}
	return nil
}
func (s *Store) SaveWork(ctx context.Context, owner string, scope core.FocusScope, in core.WorkChange) (core.FocusDetail, error) {
	return withComposition(ctx, s, owner, scope, func(c *compositionTx) (core.FocusDetail, error) {
		d, err := c.detail(in.FocusID)
		if err != nil {
			return d, err
		}
		for _, e := range d.Elements {
			if e.ID != in.ElementID {
				continue
			}
			if e.Work == nil || e.Locked || in.Work == nil {
				return d, core.ErrFocus
			}
			if e.ContentRevision != in.ContentRevision {
				return d, core.ErrConflict
			}
			w := *in.Work
			w.Items = make([]core.ListItem, 0, len(in.Work.Items))
			for _, item := range in.Work.Items {
				if e.Type != core.ListType || !unusedListRow(item) {
					w.Items = append(w.Items, item)
				}
			}
			if err = c.reconcileItems(e.ID, &w, e.Work); err != nil {
				return d, err
			}
			if err = c.persistWork(e.ID, e.Type, &w, false); err != nil {
				return d, err
			}
			if _, err = c.tx.ExecContext(ctx, "UPDATE focus_elements SET content_revision=content_revision+1 WHERE id=?", e.ID); err != nil {
				return d, err
			}
			if _, err = c.tx.ExecContext(ctx, "UPDATE focuses SET revision=revision+1,modified_at=? WHERE id=?", time.Now().UTC().Format(projectTimestamp), in.FocusID); err != nil {
				return d, err
			}
			return c.detail(in.FocusID)
		}
		return d, core.ErrFocusMissing
	})
}

const workParents = ` FROM element_work b JOIN focus_elements e ON e.id=b.id JOIN focuses f ON f.id=e.focus_id JOIN workspaces w ON w.id=f.workspace_id JOIN projects p ON p.id=w.project_id `
const liveParents = " p.profile_id=? AND p.deleted=0 AND w.deleted=0 AND p.initiated=0 "

func (s *Store) Milestones(ctx context.Context, owner string) ([]core.Milestone, error) {
	out := []core.Milestone{}
	rows, err := s.db.QueryContext(ctx, `SELECT p.id,w.id,f.id,e.id,p.name,json_extract(b.payload,'$.title'),json_extract(b.payload,'$.completed'),json_extract(b.payload,'$.date')`+workParents+"WHERE "+liveParents+" AND e.type='wb07.milestone' ORDER BY p.name,w.position,f.position,e.position", owner)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var m core.Milestone
		if err = rows.Scan(&m.ProjectID, &m.WorkspaceID, &m.FocusID, &m.ElementID, &m.ProjectName, &m.Title, &m.Completed, &m.Date); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}
func (s *Store) Policy(ctx context.Context, owner string, in core.PolicyRequest) (core.Policy, error) {
	return withComposition(ctx, s, owner, in.FocusScope, func(c *compositionTx) (core.Policy, error) {
		var p core.Policy
		if in.FocusID != "" {
			if _, err := c.focus(in.FocusID); err != nil {
				return p, err
			}
		}
		if in.Level != "" {
			res, err := c.tx.ExecContext(ctx, "UPDATE projects SET notification_revision=notification_revision+1 WHERE id=? AND notification_revision=?", in.ProjectID, in.Revision)
			if err != nil {
				return p, err
			}
			n, err := res.RowsAffected()
			if err != nil {
				return p, err
			}
			if n == 0 {
				return p, core.ErrConflict
			}
			switch in.Level {
			case "project":
				if in.Enabled == nil {
					return p, core.ErrFocus
				}
				_, err = c.tx.ExecContext(ctx, "UPDATE projects SET notifications=? WHERE id=?", *in.Enabled, in.ProjectID)
			case "focus":
				if in.FocusID == "" {
					return p, core.ErrFocus
				}
				_, err = c.tx.ExecContext(ctx, "UPDATE focuses SET notifications=? WHERE id=?", in.Enabled, in.FocusID)
			default:
				return p, core.ErrFocus
			}
			if err != nil {
				return p, err
			}
		}
		err := c.tx.QueryRowContext(ctx, "SELECT notifications,notification_revision,(SELECT notifications FROM focuses WHERE id=?) FROM projects WHERE id=?", in.FocusID, in.ProjectID).Scan(&p.ProjectEnabled, &p.Revision, &p.FocusOverride)
		return p, err
	})
}

func (s *Store) SelectWorkTarget(ctx context.Context, owner string, in core.WorkNavigation) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	t := in.Target
	var valid bool
	if in.SourceID != "" {
		if !uuid7.MatchString(in.SourceID) || t.ItemID != "" {
			return core.ErrFocusMissing
		}
		err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM element_references r JOIN native_sources s ON s.id=r.source_id
            JOIN focus_elements e ON e.id=r.element_id JOIN focuses f ON f.id=e.focus_id JOIN workspaces w ON w.id=f.workspace_id
            JOIN projects p ON p.id=w.project_id WHERE s.id=? AND s.kind='file' AND s.deleted=0 AND p.profile_id=? AND p.id=?
            AND w.id=? AND f.id=? AND e.id=? AND p.deleted=0 AND w.deleted=0 AND p.initiated=0)`, in.SourceID, owner, t.ProjectID, t.WorkspaceID, t.FocusID, t.ElementID).Scan(&valid)
	} else {
		err = tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 "+workParents+" WHERE "+liveParents+` AND p.id=? AND w.id=? AND f.id=? AND e.id=? AND
 ((e.type='wb07.milestone' AND ?='') OR (e.type='wb09.list' AND EXISTS(SELECT 1 FROM json_each(b.payload,'$.items') j WHERE json_extract(j.value,'$.id')=?))))`, owner, t.ProjectID, t.WorkspaceID, t.FocusID, t.ElementID, t.ItemID, t.ItemID).Scan(&valid)
	}
	if err != nil {
		return err
	}
	if !valid {
		return core.ErrFocusMissing
	}
	if in.Origin.ProjectID != "" {
		var pending bool
		var revision int64
		err = tx.QueryRowContext(ctx, "SELECT initiated,workspace_revision FROM projects WHERE id=? AND profile_id=? AND deleted=0 AND (initiated=0 OR initiation_context=?)", in.Origin.ProjectID, owner, s.initiationContext()).Scan(&pending, &revision)
		if err != nil {
			return err
		}
		if pending != in.Discard || revision != in.WorkspaceRevision {
			return core.ErrConflict
		}
		if pending {
			if _, err = tx.ExecContext(ctx, "UPDATE projects SET name='',deleted=1,revision=revision+1,modified_at=? WHERE id=?", time.Now().UTC().Format(projectTimestamp), in.Origin.ProjectID); err != nil {
				return err
			}
		}
	} else if in.Discard {
		return core.ErrEnvironment
	}
	if s.client != nil {
		if err = tx.Commit(); err != nil {
			return err
		}
		s.client.WorkspaceID = t.WorkspaceID
		s.client.Viewport = core.Viewport{}
		return nil
	}
	if _, err = tx.ExecContext(ctx, "UPDATE projects SET workspace_revision=workspace_revision+1,selected_workspace=? WHERE id=? AND selected_workspace<>?", t.WorkspaceID, t.ProjectID, t.WorkspaceID); err != nil {
		return err
	}
	return tx.Commit()
}
