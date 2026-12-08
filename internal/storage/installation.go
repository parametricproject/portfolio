// SPDX-License-Identifier: Apache-2.0
package storage

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"errors"
	"portfolio/internal/core"
	"time"
)

// IssueSetup replaces any outstanding grant while the host is stopped and
// holds the installation lock. Only its digest enters the registry.
func (s *Store) IssueSetup(ctx context.Context) (string, error) {
	var raw [32]byte
	rand.Read(raw[:])
	credential := base64.RawURLEncoding.EncodeToString(raw[:])
	digest := sha256.Sum256([]byte(credential))
	r, err := s.reg.ExecContext(ctx, `INSERT OR REPLACE INTO setup_grant SELECT 1,?,? WHERE NOT EXISTS (SELECT 1 FROM host_owner)`, digest[:], time.Now().Add(15*time.Minute).Unix())
	if err != nil {
		return "", err
	}
	n, err := r.RowsAffected()
	if err != nil {
		return "", err
	}
	if n != 1 {
		return "", errors.New("owner already initialized")
	}
	return credential, nil
}

func (s *Store) ClaimOwner(ctx context.Context, credential, password string) error {
	tx, err := s.reg.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	digest := sha256.Sum256([]byte(credential))
	r, err := tx.ExecContext(ctx, "DELETE FROM setup_grant WHERE digest=? AND expires>?", digest[:], time.Now().Unix())
	if err != nil {
		return err
	}
	n, err := r.RowsAffected()
	if err != nil {
		return err
	}
	if n != 1 {
		return ErrOwnerCredential
	}
	if err = setOwnerPassword(ctx, tx, password, false); err != nil {
		return err
	}
	return tx.Commit()
}

type credentialWriter interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
}

func (s *Store) Identity(ctx context.Context) (installation, owner string, err error) {
	err = s.reg.QueryRowContext(ctx, "SELECT installation_id,owner_id FROM installation WHERE singleton=1").Scan(&installation, &owner)
	return
}
func (s *Store) SessionPolicy(ctx context.Context) (p core.SessionPolicy, err error) {
	err = s.reg.QueryRowContext(ctx, "SELECT http_hours,protected_hours,remembered_hours FROM installation WHERE singleton=1").Scan(&p.HTTPHours, &p.ProtectedHours, &p.RememberedHours)
	if err == nil && !p.Valid() {
		err = errors.New("invalid stored session policy")
	}
	return
}
func (s *Store) SaveSessionPolicy(ctx context.Context, p core.SessionPolicy) error {
	if !p.Valid() {
		return core.ErrInvalid
	}
	_, err := s.reg.ExecContext(ctx, "UPDATE installation SET http_hours=?,protected_hours=?,remembered_hours=? WHERE singleton=1", p.HTTPHours, p.ProtectedHours, p.RememberedHours)
	return err
}
func (s *Store) RequireHTTPS(ctx context.Context, required bool) error {
	_, err := s.reg.ExecContext(ctx, "UPDATE installation SET https_required=? WHERE singleton=1", required)
	return err
}
func (s *Store) HTTPSRequired(ctx context.Context) (required bool, err error) {
	err = s.reg.QueryRowContext(ctx, "SELECT https_required FROM installation WHERE singleton=1").Scan(&required)
	return
}
