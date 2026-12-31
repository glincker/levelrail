package appkeys

import (
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

type keyState struct {
	tokens   float64
	refilled time.Time
	day      string
	used     int64
}

type usageKey struct{ id, day string }

// Meter enforces each key's rate and daily quota in memory and collects the
// counts that Flush writes to the store.
type Meter struct {
	mu       sync.Mutex
	states   map[string]*keyState
	pending  map[usageKey]*store.DomainAPIKeyUsage
	lastUsed map[string]time.Time
	// seeded is the day whose stored counts were loaded.
	seeded string
	seed   map[string]int64
}

// NewMeter returns an empty meter.
func NewMeter() *Meter {
	return &Meter{states: map[string]*keyState{}, pending: map[usageKey]*store.DomainAPIKeyUsage{}, lastUsed: map[string]time.Time{}}
}

// Admit counts one request for k, or reports how long to wait.
func (m *Meter) Admit(k store.DomainAPIKey, now time.Time) (retryAfter time.Duration, ok bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	// A request from just before midnight counts for the new day once that day is loaded.
	day := max(Day(now), m.seeded)
	s := m.states[k.ID]
	if s == nil {
		s = &keyState{tokens: float64(k.RPM), refilled: now}
		m.states[k.ID] = s
	}
	if s.day != day {
		s.day, s.used = day, 0
		if m.seeded == day {
			s.used = m.seed[k.ID]
		}
	}
	u := m.pending[usageKey{k.ID, day}]
	if u == nil {
		u = &store.DomainAPIKeyUsage{KeyID: k.ID, Day: day}
		m.pending[usageKey{k.ID, day}] = u
	}
	if k.DailyQuota > 0 && s.used >= int64(k.DailyQuota) {
		u.Limited++
		return now.UTC().Truncate(24 * time.Hour).Add(24 * time.Hour).Sub(now), false
	}
	if k.RPM > 0 {
		rate := float64(k.RPM) / 60
		s.tokens = min(float64(k.RPM), s.tokens+now.Sub(s.refilled).Seconds()*rate)
		s.refilled = now
		if s.tokens < 1 {
			u.Limited++
			return time.Duration((1 - s.tokens) / rate * float64(time.Second)), false
		}
		s.tokens--
	}
	s.used++
	u.Allowed++
	m.lastUsed[k.ID] = now
	return 0, true
}
