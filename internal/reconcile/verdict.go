package reconcile

import (
	"sync"
	"time"
)

// verdictLedger keeps each controller's latest pass, so a caller can tell a
// Ready verdict that saw its change from one written before it.
type verdictLedger struct {
	mu      sync.Mutex
	entries map[string]verdictEntry
}

type verdictEntry struct {
	started, done time.Time
	ready         bool
}

func (l *verdictLedger) record(name string, started, done time.Time, ready bool) {
	// ref: 0bda2613c56f
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.entries == nil {
		l.entries = map[string]verdictEntry{}
	}
	l.entries[name] = verdictEntry{started: started, done: done, ready: ready}
}

func (l *verdictLedger) readyAfter(name string, since time.Time) (time.Time, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	e, ok := l.entries[name]
	if !ok || !e.ready || e.started.Before(since) {
		return time.Time{}, false
	}
	return e.done, true
}

// ReadyPassAfter reports when name's latest pass finished Ready, if that pass
// began at or after since; an unchanged status is not rewritten, so its stored time cannot tell.
func (e *Engine) ReadyPassAfter(name string, since time.Time) (time.Time, bool) {
	return e.verdicts.readyAfter(name, since)
}

func resultReady(r Result) bool {
	for _, c := range r.Conditions {
		if c.Type == ConditionTypeReady {
			return c.Status == ConditionTrue
		}
	}
	return false
}
