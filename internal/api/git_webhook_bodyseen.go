package api

import (
	"crypto/sha256"
	"encoding/hex"
	"sync"
	"time"
)

// webhookBodySeen remembers recent signed bodies so a captured request
// cannot be replayed with a changed or missing delivery header, which the
// signature does not cover. The zero value is ready to use.
type webhookBodySeen struct {
	mu   sync.Mutex
	seen map[string]time.Time
}

func webhookBodyKey(provider, app string, body []byte) string {
	sum := sha256.Sum256(body)
	return provider + "|" + app + "|" + hex.EncodeToString(sum[:])
}

// claim records the body and reports true, or reports false when the same
// body was claimed within window.
func (s *webhookBodySeen) claim(key string, now time.Time, window time.Duration) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.seen == nil {
		s.seen = map[string]time.Time{}
	}
	for k, at := range s.seen {
		// A zero time marks a claim whose handler is still running.
		if !at.IsZero() && now.Sub(at) >= window {
			delete(s.seen, k)
		}
	}
	if _, ok := s.seen[key]; ok {
		return false
	}
	s.seen[key] = now
	return true
}

// hold keeps a claim from expiring until finish or release.
func (s *webhookBodySeen) hold(key string) { s.restamp(key, time.Time{}) }

// finish starts a held claim's replay window.
func (s *webhookBodySeen) finish(key string, now time.Time) { s.restamp(key, now) }

func (s *webhookBodySeen) restamp(key string, at time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.seen[key]; ok {
		s.seen[key] = at
	}
}

// release forgets a body so a failed delivery can be retried by the provider.
func (s *webhookBodySeen) release(key string) {
	s.mu.Lock()
	delete(s.seen, key)
	s.mu.Unlock()
}
