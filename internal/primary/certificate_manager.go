// SPDX-License-Identifier: Apache-2.0
package primary

import (
	"bytes"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"encoding/pem"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"
)

var ErrCertificate = errors.New("certificate replacement")

var ErrCertificateStorage = errors.New("replacement was not published")

var ErrCertificateDurability = errors.New("active certificate published; directory durability unconfirmed")

// Host provisioning supplies the bootstrap pair. Subsequent pairs occupy one
// atomically replaced file in the same protected administrative directory.
type CertificateManager struct {
	publication    sync.Mutex
	path, hostname string
	active         atomic.Pointer[tls.Certificate]
}

func LoadCertificateManager(path string) (TLSConfig, *tls.Config, *CertificateManager, error) {
	c, err := readTLSConfig(path)
	if err != nil {
		return c, nil, nil, err
	}
	if info, e := os.Stat(filepath.Dir(path)); e != nil || info.Mode().Perm()&0022 != 0 {
		return c, nil, nil, errors.New("TLS directory must be writable only by its owner")
	}
	u, err := url.Parse(c.Origin)
	if err != nil {
		return c, nil, nil, err
	}
	m := &CertificateManager{path: filepath.Join(filepath.Dir(path), "portfolio-active.pem"), hostname: u.Hostname()}
	var cfg *tls.Config
	if info, e := os.Lstat(m.path); e == nil {
		if !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 || info.Size() > 128<<10 {
			return c, nil, nil, errors.New("unsafe active certificate bundle")
		}
		// Reuse file checks and origin/listen validation with a single protected PEM.
		cfg, err = validateTLSFiles(c, time.Now(), m.path)
	} else if os.IsNotExist(e) {
		cfg, err = ValidateTLS(c, time.Now())
	} else {
		return c, nil, nil, e
	}
	if err != nil {
		return c, nil, nil, err
	}
	m.active.Store(&cfg.Certificates[0])
	cfg.Certificates = nil
	cfg.GetCertificate = func(*tls.ClientHelloInfo) (*tls.Certificate, error) { return m.active.Load(), nil }
	return c, cfg, m, nil
}

// Status identifies the leaf offered to new handshakes. Read both fields from one snapshot.
func (m *CertificateManager) Status() (time.Time, string) {
	cert := m.active.Load()
	digest := sha256.Sum256(cert.Certificate[0])
	return cert.Leaf.NotAfter, hex.EncodeToString(digest[:])
}

func (m *CertificateManager) Replace(chain, key string) error {
	return m.replace(chain, key, os.Open, os.Rename)
}

func (m *CertificateManager) replace(chain, key string, openDir func(string) (*os.File, error), rename func(string, string) error) error {

	pair, err := tls.X509KeyPair([]byte(chain), []byte(key))
	if err != nil {
		return fmt.Errorf("%w: chain and private key must match", ErrCertificate)
	}
	validated, err := validateChain(pair, m.hostname, time.Now())
	if err != nil {
		return fmt.Errorf("%w: %s", ErrCertificate, err)
	}
	// Store exactly the validated pair. PEM decoders can skip additional blocks
	// in either input, which would change the pair loaded from a combined file.
	var bundle bytes.Buffer
	for _, der := range pair.Certificate {
		if err := pem.Encode(&bundle, &pem.Block{Type: "CERTIFICATE", Bytes: der}); err != nil {
			return err
		}
	}
	der, err := x509.MarshalPKCS8PrivateKey(pair.PrivateKey)
	if err != nil {
		return err
	}
	if err := pem.Encode(&bundle, &pem.Block{Type: "PRIVATE KEY", Bytes: der}); err != nil {
		return err
	}
	if bundle.Len() > 128<<10 {
		return fmt.Errorf("%w: certificate bundle too large", ErrCertificate)
	}
	m.publication.Lock()
	defer m.publication.Unlock()
	dir := filepath.Dir(m.path)
	d, err := openDir(dir)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrCertificateStorage, err)
	}
	defer d.Close()
	f, err := os.CreateTemp(dir, ".portfolio-certificate-")
	if err != nil {
		return fmt.Errorf("%w: %w", ErrCertificateStorage, err)
	}
	defer os.Remove(f.Name())
	if _, err = f.Write(bundle.Bytes()); err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err != nil {
		return fmt.Errorf("%w: %w", ErrCertificateStorage, err)
	}
	if closeErr != nil {
		return fmt.Errorf("%w: %w", ErrCertificateStorage, closeErr)
	}
	if err = rename(f.Name(), m.path); err != nil {
		return fmt.Errorf("%w: %w", ErrCertificateStorage, err)
	}
	m.active.Store(&validated.Certificates[0])
	// Rename publishes the pair. A directory sync is required to confirm crash durability.
	if err := d.Sync(); err != nil {
		return ErrCertificateDurability
	}
	return nil
}
