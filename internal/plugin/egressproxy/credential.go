package egressproxy

import (
	"crypto/subtle"
	"net/http"

	"github.com/glincker/levelrail/internal/plugin/egress"
)

// CredentialStore verifies a plugin's proxy credential.
type CredentialStore interface {
	Verify(plugin, secret string) bool
}

// HashedCredentials is a CredentialStore over plugin to secret hash.
type HashedCredentials struct {
	hashes map[string]egress.SecretHash
}

// NewHashedCredentials copies the map so later edits cannot change it.
func NewHashedCredentials(hashes map[string]egress.SecretHash) *HashedCredentials {
	c := make(map[string]egress.SecretHash, len(hashes))
	for k, v := range hashes {
		c[k] = v
	}
	return &HashedCredentials{hashes: c}
}

// Verify compares in constant time and does the same work for an unknown
// plugin, so timing does not reveal which names exist.
func (h *HashedCredentials) Verify(plugin, secret string) bool {
	want, known := h.hashes[plugin]
	got := egress.HashSecret(secret)
	eq := subtle.ConstantTimeCompare(want[:], got[:]) == 1
	return known && eq
}

// proxyCredentials reads Basic credentials from Proxy-Authorization.
func proxyCredentials(r *http.Request) (user, pass string, ok bool) {
	v := r.Header.Get("Proxy-Authorization")
	if v == "" {
		return "", "", false
	}
	return (&http.Request{Header: http.Header{"Authorization": {v}}}).BasicAuth()
}
