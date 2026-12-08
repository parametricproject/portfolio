// SPDX-License-Identifier: Apache-2.0
package primary

import (
	"crypto/tls"
	"crypto/x509"
	"errors"
	"net"
	"net/netip"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

type TLSConfig struct {
	Origin    string
	Listen    string
	ChainPath string
	KeyPath   string
}

// ValidateTLS performs local validation without binding a socket. Client trust
// is established in each consumer browser independently.
func ValidateTLS(c TLSConfig, now time.Time) (*tls.Config, error) {
	return validateTLSFiles(c, now, "")
}
func validateTLSFiles(c TLSConfig, now time.Time, bundle string) (*tls.Config, error) {
	u, err := url.Parse(c.Origin)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.Path != "" || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || u.String() != c.Origin {
		return nil, errors.New("canonical origin must be an HTTPS origin without path, credentials, query or fragment")
	}
	if u.Hostname() != strings.ToLower(u.Hostname()) || strings.HasSuffix(u.Host, ":") {
		return nil, errors.New("use a lowercase canonical host and explicit valid port")
	}
	if p := u.Port(); p != "" {
		n, e := strconv.ParseUint(p, 10, 16)
		if e != nil || n == 0 || n == 443 || strconv.FormatUint(n, 10) != p {
			return nil, errors.New("invalid or noncanonical browser origin port")
		}
	}
	host, port, err := net.SplitHostPort(c.Listen)
	ip, ipErr := netip.ParseAddr(host)
	n, portErr := strconv.ParseUint(port, 10, 16)
	if err != nil || ipErr != nil || ip.Zone() != "" || portErr != nil || n == 0 || (!ip.IsPrivate() && !ip.IsLoopback() && !ip.IsUnspecified()) {
		return nil, errors.New("specify a LAN, wildcard or loopback listening IP and port")
	}
	if c.KeyPath == c.ChainPath {
		return nil, errors.New("separate certificate chain and private key required")
	}
	if bundle != "" {
		c.KeyPath = bundle
		c.ChainPath = bundle
	}
	for _, p := range []string{c.KeyPath, c.ChainPath} {
		info, e := os.Lstat(p)
		if e != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0022 != 0 || p == c.KeyPath && info.Mode().Perm()&0077 != 0 {
			return nil, errors.New("unsafe or missing certificate file")
		}
	}
	key, err := tls.LoadX509KeyPair(c.ChainPath, c.KeyPath)
	if err != nil {
		return nil, errors.New("cannot load matching certificate chain and key")
	}
	return validateChain(key, u.Hostname(), now)
}

func validateChain(key tls.Certificate, hostname string, now time.Time) (*tls.Config, error) {
	var child *x509.Certificate
	for i, raw := range key.Certificate {
		cert, e := x509.ParseCertificate(raw)
		if e != nil || now.Before(cert.NotBefore) || !now.Before(cert.NotAfter) {
			return nil, errors.New("invalid or expired certificate chain")
		}
		if child != nil && child.CheckSignatureFrom(cert) != nil {
			return nil, errors.New("invalid certificate chain order or issuer")
		}
		child = cert
		if i == 0 {
			key.Leaf = cert
		}
		if i == 0 && len(cert.ExtKeyUsage) > 0 {
			server := false
			for _, usage := range cert.ExtKeyUsage {
				if usage == x509.ExtKeyUsageServerAuth || usage == x509.ExtKeyUsageAny {
					server = true
				}
			}
			if !server {
				return nil, errors.New("leaf certificate lacks TLS server usage")
			}
		}
		if i == 0 && cert.VerifyHostname(strings.TrimSuffix(hostname, ".")) != nil {
			return nil, errors.New("certificate does not cover canonical hostname")
		}
	}
	return &tls.Config{MinVersion: tls.VersionTLS13, CurvePreferences: []tls.CurveID{tls.X25519MLKEM768, tls.X25519, tls.CurveP256}, Certificates: []tls.Certificate{key}}, nil
}
