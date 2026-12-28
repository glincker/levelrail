package certfallback

import (
	"context"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"fmt"
	"path"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

// PublicHosts returns the lowercase names covered by a stored, unexpired
// certificate from a public CA. Staging and local issuers do not count.
func PublicHosts(ctx context.Context, s Store) (map[string]bool, error) {
	// ref: a958d3d64845
	keys, err := s.ListCertStorageKeys(ctx, certsPrefix, true)
	if err != nil {
		return nil, fmt.Errorf("certfallback: list cert storage: %w", err)
	}
	out := map[string]bool{}
	for _, key := range keys {
		if path.Ext(key) != ".crt" || strings.Contains(key, "staging") {
			continue
		}
		v, err := s.GetCertStorageValue(ctx, key)
		if errors.Is(err, store.ErrCertStorageKeyNotFound) {
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("certfallback: read %q: %w", key, err)
		}
		block, _ := pem.Decode(v.Value)
		if block == nil {
			continue
		}
		cert, err := x509.ParseCertificate(block.Bytes)
		if err != nil || IsLocalIssuerCert(key, cert) || time.Now().After(cert.NotAfter) {
			continue
		}
		for _, n := range append([]string{cert.Subject.CommonName}, cert.DNSNames...) {
			if n = strings.ToLower(strings.TrimSpace(n)); n != "" {
				out[n] = true
			}
		}
	}
	return out, nil
}

// Covers reports whether a PublicHosts set holds the host by name or by a wildcard one label up.
func Covers(set map[string]bool, host string) bool {
	host = strings.ToLower(host)
	if set[host] {
		return true
	}
	_, parent, ok := strings.Cut(host, ".")
	return ok && set["*."+parent]
}
