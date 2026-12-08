// SPDX-License-Identifier: Apache-2.0
package primary

import (
	"crypto/tls"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"time"
)

// LoadTLS reads only an explicit host-supplied file. Its certificate paths
// are absolute so that replacing the working directory cannot change identity.
func LoadTLS(path string) (TLSConfig, *tls.Config, error) {
	c, err := readTLSConfig(path)
	if err != nil {
		return c, nil, err
	}
	cfg, err := ValidateTLS(c, time.Now())
	return c, cfg, err
}
func readTLSConfig(path string) (TLSConfig, error) {
	var c TLSConfig
	bad := errors.New("expected private regular HTTPS configuration with absolute certificate paths")
	if !filepath.IsAbs(path) {
		return c, bad
	}
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0022 != 0 || info.Size() > 16384 {
		return c, bad
	}
	file, err := os.Open(path)
	if err != nil {
		return c, bad
	}
	defer file.Close()
	d := json.NewDecoder(io.LimitReader(file, 16385))
	d.DisallowUnknownFields()
	if d.Decode(&c) != nil || d.Decode(new(any)) != io.EOF || !filepath.IsAbs(c.KeyPath) || !filepath.IsAbs(c.ChainPath) {
		return c, bad
	}
	return c, nil
}
