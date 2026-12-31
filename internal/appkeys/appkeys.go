// Package appkeys holds the rules for API keys that guard an app's domain.
package appkeys

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"net/textproto"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/tokenhash"
)

const (
	// DefaultHeader carries the key unless the gate names another header.
	DefaultHeader = "X-API-Key"

	secretPrefix = "ak_"
	shownPrefix  = 8
)

// ErrHeaderName means a header cannot carry an app key.
var ErrHeaderName = errors.New("header name is not allowed")

// Secret is a freshly generated key. Plaintext is shown once and never stored.
type Secret struct {
	ID        string
	Plaintext string
	Hash      string
	Prefix    string
}

// NewSecret generates a key and its identifier.
func NewSecret() (Secret, error) {
	b := make([]byte, 40)
	if _, err := rand.Read(b); err != nil {
		return Secret{}, fmt.Errorf("appkeys: generate key: %w", err)
	}
	plain := secretPrefix + base64.RawURLEncoding.EncodeToString(b[:32])
	return Secret{
		ID:        "key_" + hex.EncodeToString(b[32:]),
		Plaintext: plain,
		Hash:      tokenhash.Sum(plain),
		Prefix:    plain[:shownPrefix],
	}, nil
}

var refusedHeaders = map[string]bool{
	"Host": true, "Cookie": true, "Authorization": true, "Proxy-Authorization": true,
	"Connection": true, "Keep-Alive": true, "Proxy-Authenticate": true, "Proxy-Connection": true,
	"Te": true, "Trailer": true, "Transfer-Encoding": true, "Upgrade": true,
	"Content-Length": true, "Content-Type": true, "Forwarded": true, "X-Real-Ip": true,
	"X-User": true, "X-Email": true, "X-Name": true,
}

// HeaderName returns the canonical form of the header that carries the key,
// DefaultHeader for an empty name.
func HeaderName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return DefaultHeader, nil
	}
	if len(name) > 64 {
		return "", ErrHeaderName
	}
	for _, c := range name {
		if c != '-' && (c < '0' || c > '9') && (c < 'a' || c > 'z') && (c < 'A' || c > 'Z') {
			return "", ErrHeaderName
		}
	}
	name = textproto.CanonicalMIMEHeaderKey(name)
	if refusedHeaders[name] || strings.HasPrefix(name, "X-Forwarded-") || strings.HasPrefix(name, "X-Levelrail-") || strings.HasPrefix(name, "X-Gate-") {
		return "", ErrHeaderName
	}
	return name, nil
}

// Usable reports whether k still works at now.
func Usable(k store.DomainAPIKey, now time.Time) bool {
	if k.RevokedAt != nil && !now.Before(*k.RevokedAt) {
		return false
	}
	return k.ExpiresAt == nil || now.Before(*k.ExpiresAt)
}

// Day is the UTC day a request is counted against.
func Day(t time.Time) string { return t.UTC().Format(time.DateOnly) }
