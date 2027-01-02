package api

import (
	"sync"
	"time"
)

// Why a sender of an existing hook was turned away.
const (
	inboxRefusedSignature = "bad_signature"
	inboxRefusedHeaders   = "headers_too_large"
	inboxRefusedBody      = "body_too_large"
	inboxRefusedRate      = "rate_limited"
	inboxRefusedAppFull   = "inbox_full"
	inboxRefusedFull      = "server_full"
	inboxRefusedSecret    = "secret_unavailable"
)

// webhookInboxRefusalMax bounds the memory used, whatever the number of hooks.
const webhookInboxRefusalMax = 1024

// webhookInboxRefusal holds no request content: only why, how often and when.
type webhookInboxRefusal struct {
	Reason string    `json:"reason"`
	Count  int       `json:"count"`
	At     time.Time `json:"at"`
}

type webhookInboxRefusals struct {
	mu sync.Mutex
	m  map[string]webhookInboxRefusal
}

// record must only be called for a hook that exists and whose address token matched.
func (s *webhookInboxRefusals) record(hookID, reason string) {
	// ref: cf4272fd587d
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.m == nil {
		s.m = map[string]webhookInboxRefusal{}
	}
	last, ok := s.m[hookID]
	if !ok && len(s.m) >= webhookInboxRefusalMax {
		var oldest string
		for id, r := range s.m {
			if oldest == "" || r.At.Before(s.m[oldest].At) {
				oldest = id
			}
		}
		delete(s.m, oldest)
	}
	if last.Reason != reason {
		last = webhookInboxRefusal{Reason: reason}
	}
	last.Count++
	last.At = time.Now().UTC()
	s.m[hookID] = last
}

func (s *webhookInboxRefusals) last(hookID string) *webhookInboxRefusal {
	s.mu.Lock()
	defer s.mu.Unlock()
	r, ok := s.m[hookID]
	if !ok {
		return nil
	}
	return &r
}

func (s *webhookInboxRefusals) forget(hookID string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.m, hookID)
}
