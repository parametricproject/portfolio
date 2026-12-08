// SPDX-License-Identifier: Apache-2.0
package storage

import (
	"context"
	"encoding/json"
	"portfolio/internal/core"
	"strings"
)

// A generation change invalidates presentation hints even if a restored object
// happens to reuse an ID. Leaving the location nil preserves same-generation hints.
func (s *Store) SaveWorkLocation(ctx context.Context, scope core.ClientContext, device core.DeviceInfo, at string, location *core.WorkLocation) error {
	var value any
	if location != nil {
		b, err := json.Marshal(location)
		if err != nil {
			return err
		}
		value = string(b)
	}
	result, err := s.reg.ExecContext(ctx, `UPDATE client_contexts SET location=COALESCE(?,CASE WHEN generation=? THEN location ELSE '{}' END),generation=?,device_label=?,device_description=?,last_activity=? WHERE id=? AND profile_id=? AND EXISTS(SELECT 1 FROM profile_generations WHERE profile_id=? AND generation=?)`, value, scope.Generation, scope.Generation, device.DeviceLabel, device.DeviceDescription, at, scope.ContextID, scope.ProfileID, scope.ProfileID, scope.Generation)
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err == nil && n != 1 {
		return core.ErrConflict
	}
	return err
}
func (s *Store) SavedWork(ctx context.Context) ([]core.SavedWork, error) {
	rows, err := s.reg.QueryContext(ctx, `SELECT c.id,c.profile_id,g.generation,c.device_label,c.device_description,c.last_activity,CASE WHEN c.generation=g.generation THEN c.location ELSE '{}' END FROM client_contexts c JOIN profile_generations g ON g.profile_id=c.profile_id ORDER BY c.last_activity DESC,c.id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	work := []core.SavedWork{}
	for rows.Next() {
		var w core.SavedWork
		var location string
		if err = rows.Scan(&w.ContextID, &w.ProfileID, &w.Generation, &w.DeviceLabel, &w.DeviceDescription, &w.LastActivity, &location); err != nil {
			return nil, err
		}
		if err = json.Unmarshal([]byte(location), &w.WorkLocation); err != nil {
			return nil, err
		}
		work = append(work, w)
	}
	return work, rows.Err()
}

func (s *Store) LabelWork(ctx context.Context, ids []string, label string) error {
	if len(ids) == 0 {
		return nil
	}
	args := []any{label}
	for _, id := range ids {
		args = append(args, id)
	}
	// Only the placeholder count derives from the caller. Values remain bound.
	marks := strings.TrimSuffix(strings.Repeat("?,", len(ids)), ",")
	_, err := s.reg.ExecContext(ctx, "UPDATE client_contexts SET device_label=? WHERE id IN ("+marks+")", args...)
	return err
}
