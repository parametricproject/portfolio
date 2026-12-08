// SPDX-License-Identifier: Apache-2.0
package storage

import (
	"context"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"errors"
	"portfolio/internal/core"
	"unicode/utf8"
)

const ownerIterations = 600000

var ErrOwnerCredential = errors.New("owner credential unavailable or invalid")

// SetOwnerPassword is a local administration operation under the installation
// lock. Recovery requires an existing verifier. Initialization requires none.
func (s *Store) SetOwnerPassword(ctx context.Context, password string, recovery bool) error {
	return setOwnerPassword(ctx, s.reg, password, recovery)
}

func setOwnerPassword(ctx context.Context, db credentialWriter, password string, recovery bool) error {
	if !utf8.ValidString(password) || utf8.RuneCountInString(password) < 15 || len(password) > 1024 {
		return core.ErrInvalid
	}
	var salt [16]byte
	rand.Read(salt[:])
	digest, err := pbkdf2.Key(sha256.New, password, salt[:], ownerIterations, 32)
	if err != nil {
		return err
	}
	q := "INSERT INTO host_owner(singleton,salt,verifier,version) VALUES(1,?,?,1) ON CONFLICT(singleton) DO NOTHING"
	if recovery {
		q = "UPDATE host_owner SET salt=?,verifier=?,version=version+1 WHERE singleton=1"
	}
	result, err := db.ExecContext(ctx, q, salt[:], digest)
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err == nil && n != 1 {
		return ErrOwnerCredential
	}
	return err
}

func (s *Store) VerifyOwnerPassword(ctx context.Context, password string) (int64, error) {
	if len(password) > 1024 {
		return 0, ErrOwnerCredential
	}
	var salt, stored []byte
	var version int64
	err := s.reg.QueryRowContext(ctx, "SELECT salt,verifier,version FROM host_owner WHERE singleton=1").Scan(&salt, &stored, &version)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, ErrOwnerCredential
	}
	if err != nil {
		return 0, err
	}
	derived, err := pbkdf2.Key(sha256.New, password, salt, ownerIterations, 32)
	if err != nil {
		return 0, err
	}
	if subtle.ConstantTimeCompare(stored, derived) != 1 {
		return 0, ErrOwnerCredential
	}
	return version, nil
}

func (s *Store) OwnerInitialized(ctx context.Context) (bool, error) {
	var exists bool
	err := s.reg.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM host_owner WHERE singleton=1)").Scan(&exists)
	return exists, err
}
