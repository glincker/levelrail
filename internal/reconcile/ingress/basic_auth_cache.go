package ingress

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"fmt"
	"sync"

	"golang.org/x/crypto/bcrypt"

	"github.com/glincker/levelrail/internal/store"
)

// basicAuthHashCache reuses each domain's bcrypt hash: a fresh salt per pass would change
// the config and reload the proxy every time. In memory only, so a restart reloads once.
type basicAuthHashCache struct {
	mu      sync.Mutex
	key     []byte // per process, so a digest is useless outside it
	entries map[string]basicAuthHash
}

type basicAuthHash struct {
	digest [sha256.Size]byte
	hash   string
}

// hashFor returns domain's stored hash while password is unchanged, else a new one.
func (h *basicAuthHashCache) hashFor(domain, password string) (string, error) {
	// ref: aa05cab93fa5
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.key == nil {
		key := make([]byte, sha256.Size)
		if _, err := rand.Read(key); err != nil {
			return "", fmt.Errorf("ingress: basic auth cache key: %w", err)
		}
		h.key, h.entries = key, map[string]basicAuthHash{}
	}
	mac := hmac.New(sha256.New, h.key)
	mac.Write([]byte(password))
	var digest [sha256.Size]byte
	mac.Sum(digest[:0])
	if e, ok := h.entries[domain]; ok && hmac.Equal(e.digest[:], digest[:]) {
		return e.hash, nil
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return "", fmt.Errorf("ingress: hash basic auth password: %w", err)
	}
	h.entries[domain] = basicAuthHash{digest: digest, hash: string(hash)}
	return string(hash), nil
}

// retain drops domains without basic auth, which bounds the cache to the stored rows.
func (h *basicAuthHashCache) retain(live map[string]store.DomainBasicAuth) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for domain := range h.entries {
		if _, ok := live[domain]; !ok {
			delete(h.entries, domain)
		}
	}
}
