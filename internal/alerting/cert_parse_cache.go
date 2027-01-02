package alerting

import (
	"crypto/sha256"
	"crypto/x509"
	"log/slog"
	"os"
	"strconv"
	"sync"
)

const (
	envCertParseCacheMax     = "APP_CERT_PARSE_CACHE_MAX"
	defaultCertParseCacheMax = 2048
)

// leafCache holds parsed leaf certificates keyed by the hash of their PEM,
// so a renewed certificate never reads a stale entry. Entries are shared and
// must not be mutated.
type leafCache struct {
	mu      sync.Mutex
	max     int
	entries map[[sha256.Size]byte]*x509.Certificate
}

var leafCerts = sync.OnceValue(func() *leafCache {
	return &leafCache{max: certParseCacheMax(os.Getenv(envCertParseCacheMax))}
})

// certParseCacheMax reads the entry limit; 0 turns the cache off.
func certParseCacheMax(raw string) int {
	// ref: 5f6be047cf8d
	if raw == "" {
		return defaultCertParseCacheMax
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n < 0 {
		slog.Warn("invalid "+envCertParseCacheMax+", using the default", slog.String("value", raw))
		return defaultCertParseCacheMax
	}
	return n
}

func (c *leafCache) parse(pemBytes []byte) (*x509.Certificate, error) {
	key := sha256.Sum256(pemBytes)
	c.mu.Lock()
	cert, ok := c.entries[key]
	c.mu.Unlock()
	if ok {
		return cert, nil
	}
	cert, err := parseLeafCertificate(pemBytes)
	if err != nil || c.max == 0 {
		return cert, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	// A full cache starts over: renewals retire old entries this way.
	if c.entries == nil || len(c.entries) >= c.max {
		c.entries = make(map[[sha256.Size]byte]*x509.Certificate)
	}
	c.entries[key] = cert
	return cert, nil
}
