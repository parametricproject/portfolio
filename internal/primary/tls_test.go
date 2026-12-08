// SPDX-License-Identifier: Apache-2.0
package primary

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"math/big"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func certificatePair(t *testing.T, now time.Time) ([]byte, []byte) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	leaf := &x509.Certificate{SerialNumber: big.NewInt(1), DNSNames: []string{"primary.home"}, NotBefore: now.Add(-time.Hour), NotAfter: now.Add(time.Hour), KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}
	cert, err := x509.CreateCertificate(rand.Reader, leaf, leaf, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	private, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	return cert, private
}

func TestConsumerTLSFiles(t *testing.T) {
	now := time.Now()
	cert, private := certificatePair(t, now)
	dir := t.TempDir()
	conf := TLSConfig{"https://primary.home:8443", "192.168.1.2:8443", filepath.Join(dir, "chain"), filepath.Join(dir, "key")}
	for path, block := range map[string]*pem.Block{conf.ChainPath: {Type: "CERTIFICATE", Bytes: cert}, conf.KeyPath: {Type: "PRIVATE KEY", Bytes: private}} {
		if err := os.WriteFile(path, pem.EncodeToMemory(block), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := ValidateTLS(conf, now); err != nil {
		t.Fatal(err)
	}
	configPath := filepath.Join(dir, "host.json")
	configJSON, err := json.Marshal(conf)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(configPath, configJSON, 0600); err != nil {
		t.Fatal(err)
	}
	_, _, manager, err := LoadCertificateManager(configPath)
	if err != nil {
		t.Fatal(err)
	}
	chain := string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: cert}))
	keyPEM := string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: private}))
	if err = manager.Replace(chain, keyPEM); err != nil {
		t.Fatal(err)
	}
	if err = manager.Replace(chain, "invalid"); err == nil {
		t.Fatal("invalid replacement accepted")
	}
	_, _, reloaded, err := LoadCertificateManager(configPath)
	if err != nil {
		t.Fatal(err)
	}
	_, stored := reloaded.Status()
	_, live := manager.Status()
	if stored != live {
		t.Fatal("replacement lost on restart", err)
	}
	invalid := conf
	invalid.Listen = "8.8.8.8:8443"
	if _, err = ValidateTLS(invalid, now); err == nil {
		t.Fatal("public interface accepted")
	}
	invalid = conf
	invalid.Origin = "https://other.home"
	if _, err = ValidateTLS(invalid, now); err == nil {
		t.Fatal("wrong hostname accepted")
	}
	if _, err = ValidateTLS(conf, now.Add(time.Hour*2)); err == nil {
		t.Fatal("expired certificate accepted")
	}
	if err = os.Chmod(conf.KeyPath, 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := ValidateTLS(conf, now); err == nil {
		t.Fatal("readable key accepted")
	}
}

func TestCertificatePublication(t *testing.T) {
	now := time.Now()
	oldLeaf, oldKey := certificatePair(t, now)
	newLeaf, newKey := certificatePair(t, now)
	for _, mode := range []string{"invalid", "open-directory", "pre-rename", "post-rename-sync", "durable"} {
		t.Run(mode, func(t *testing.T) {
			dir := t.TempDir()
			conf := TLSConfig{"https://primary.home:8443", "192.168.1.2:8443", filepath.Join(dir, "cert"), filepath.Join(dir, "key")}
			encode := func(kind string, b []byte) []byte { return pem.EncodeToMemory(&pem.Block{Type: kind, Bytes: b}) }
			configPath := filepath.Join(dir, "host.json")
			cfg, err := json.Marshal(conf)
			if err != nil {
				t.Fatal(err)
			}
			for path, data := range map[string][]byte{configPath: cfg, conf.ChainPath: encode("CERTIFICATE", oldLeaf), conf.KeyPath: encode("PRIVATE KEY", oldKey)} {
				if err = os.WriteFile(path, data, 0600); err != nil {
					t.Fatal(err)
				}
			}
			_, tlsConfig, m, err := LoadCertificateManager(configPath)
			if err != nil {
				t.Fatal(err)
			}
			chain, key := string(encode("CERTIFICATE", newLeaf)), string(encode("PRIVATE KEY", newKey))
			openDir, rename := os.Open, os.Rename
			switch mode {
			case "invalid":
				key = string(encode("PRIVATE KEY", oldKey))
			case "durable":
				chain += string(encode("PRIVATE KEY", oldKey)) // ignored input block must not enter the stored bundle
			case "open-directory":
				openDir = func(string) (*os.File, error) { return nil, os.ErrPermission }
			case "pre-rename":
				rename = func(string, string) error { return os.ErrPermission }
			case "post-rename-sync":
				openDir = func(name string) (*os.File, error) {
					f, e := os.Open(name)
					if e != nil {
						return nil, e
					}
					if e = f.Close(); e != nil {
						t.Fatal(e)
					}
					return f, nil
				}
			}
			err = m.replace(chain, key, openDir, rename)
			if errors.Is(err, ErrCertificateStorage) != (mode == "open-directory" || mode == "pre-rename") || errors.Is(err, ErrCertificate) != (mode == "invalid") {
				t.Fatalf("incorrect prepublication disposition: %v", err)
			}
			if (err == nil) != (mode == "durable") || errors.Is(err, ErrCertificateDurability) != (mode == "post-rename-sync") {
				t.Fatalf("publication result: %v", err)
			}
			want := oldLeaf
			if mode == "post-rename-sync" || mode == "durable" {
				want = newLeaf
			}
			fingerprint := fmt.Sprintf("%x", sha256.Sum256(want))
			served, e := tlsConfig.GetCertificate(nil)
			if e != nil {
				t.Fatal(e)
			}
			_, status := m.Status()
			if status != fingerprint || fmt.Sprintf("%x", sha256.Sum256(served.Certificate[0])) != status {
				t.Fatal("live identity mismatch")
			}
			_, _, after, err := LoadCertificateManager(configPath)
			if err != nil {
				t.Fatal(err)
			}
			if _, got := after.Status(); got != status {
				t.Fatal("orderly restart identity mismatch")
			}
			if mode == "post-rename-sync" {
				if err = after.Replace(chain, key); err != nil {
					t.Fatal(err)
				}
				_, _, after, err = LoadCertificateManager(configPath)
				if err != nil {
					t.Fatal(err)
				}
				if _, got := after.Status(); got != fingerprint {
					t.Fatal("explicit recovery failed")
				}
			}
		})
	}
}
