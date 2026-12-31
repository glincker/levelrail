package egress

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"net/url"
)

// SecretHash is the SHA-256 of a plugin credential. Only hashes are stored.
type SecretHash [sha256.Size]byte

// HashSecret returns the stored form of a secret.
func HashSecret(secret string) SecretHash { return sha256.Sum256([]byte(secret)) }

// NewCredential returns a random secret and the hash to store for it.
func NewCredential() (secret string, hash SecretHash, err error) {
	b := make([]byte, 32)
	if _, err = rand.Read(b); err != nil {
		return "", SecretHash{}, err
	}
	secret = base64.RawURLEncoding.EncodeToString(b)
	return secret, HashSecret(secret), nil
}

// ProxyURL builds the proxy URL a plugin gets in its proxy environment.
func ProxyURL(plugin, secret, hostport string) string {
	u := url.URL{Scheme: "http", User: url.UserPassword(plugin, secret), Host: hostport}
	return u.String()
}
