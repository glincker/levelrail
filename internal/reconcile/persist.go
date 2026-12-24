package reconcile

import (
	"os"
	"strings"
	"sync"
	"time"
)

// EnvFullResync is how long an unchanged status may go without being written
// again. Zero or invalid falls back to the default.
const EnvFullResync = "APP_RECONCILE_FULL_RESYNC"

const defaultFullResync = 5 * time.Minute

// FullResyncFromEnv reads EnvFullResync.
func FullResyncFromEnv(getenv func(string) string) time.Duration {
	if getenv == nil {
		getenv = os.Getenv
	}
	if d, err := time.ParseDuration(getenv(EnvFullResync)); err == nil && d > 0 {
		return d
	}
	return defaultFullResync
}

type persistedEntry struct {
	sig string
	at  time.Time
}

// persistLedger remembers the last status written per controller so an
// unchanged status costs no database write until the full resync is due.
type persistLedger struct {
	mu      sync.Mutex
	entries map[string]persistedEntry
	// gens counts forgets, so a write that started before one is not recorded.
	gens map[string]uint64
}

func conditionsSignature(conds []Condition) string {
	var b strings.Builder
	for _, c := range conds {
		b.WriteString(c.Type)
		b.WriteByte(0)
		b.WriteString(string(c.Status))
		b.WriteByte(0)
		b.WriteString(c.Reason)
		b.WriteByte(0)
		b.WriteString(c.Message)
		b.WriteByte(1)
	}
	return b.String()
}

// due reports whether conds must be written now, with the signature and generation to record on success.
func (l *persistLedger) due(name string, conds []Condition, now time.Time, every time.Duration) (string, uint64, bool) {
	sig := conditionsSignature(conds)
	l.mu.Lock()
	defer l.mu.Unlock()
	prev, ok := l.entries[name]
	if !ok || prev.sig != sig || now.Sub(prev.at) >= every {
		return sig, l.gens[name], true
	}
	return sig, l.gens[name], false
}

func (l *persistLedger) record(name, sig string, gen uint64, now time.Time) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.gens[name] != gen {
		return
	}
	if l.entries == nil {
		l.entries = map[string]persistedEntry{}
	}
	l.entries[name] = persistedEntry{sig: sig, at: now}
}

// ForgetStatus makes the next pass rewrite name's status, for a writer that replaced it from outside.
func (e *Engine) ForgetStatus(name string) {
	e.persisted.mu.Lock()
	defer e.persisted.mu.Unlock()
	delete(e.persisted.entries, name)
	if e.persisted.gens == nil {
		e.persisted.gens = map[string]uint64{}
	}
	e.persisted.gens[name]++
}

// forget drops names no longer reconciled so the ledger does not grow with deleted apps.
func (l *persistLedger) forget(live map[string]struct{}) {
	l.mu.Lock()
	defer l.mu.Unlock()
	for name := range l.entries {
		if _, ok := live[name]; !ok {
			delete(l.entries, name)
		}
	}
}
