package loadcheck

import (
	"context"
	"errors"
	"maps"
	"net/http"
	"sync"
	"time"
)

// Run states.
const (
	StateRunning  = "running"
	StateFinished = "finished"
)

// ErrBusy means another run is in progress on this server.
var ErrBusy = errors.New("loadcheck: a run is already in progress")

// resultTTL is how long a finished result stays readable.
const resultTTL = 24 * time.Hour

// Status is the latest run of one app.
type Status struct {
	ID        string
	State     string
	URL       string
	Domain    string
	Owner     string // the app's incarnation, so a later app of the same name does not read this run
	Limits    Limits
	StartedAt time.Time
	Result    *Result
}

// Manager allows one run at a time and keeps each app's latest status in memory.
type Manager struct {
	mu      sync.Mutex
	busy    string
	dropped bool
	cancel  context.CancelFunc
	runs    map[string]Status
}

// NewManager returns an empty Manager.
func NewManager() *Manager { return &Manager{runs: map[string]Status{}} }

// Slot is the reserved right to run; Start uses it and Release gives an unused one back.
type Slot struct {
	m       *Manager
	app     string
	ctx     context.Context
	cancel  context.CancelFunc
	started bool
}

// Reserve takes the one run slot for app, before anything is sent.
func (m *Manager) Reserve(app string) (*Slot, error) {
	// ref: 199e8e53e842
	m.mu.Lock()
	defer m.mu.Unlock()
	m.expire()
	if m.busy != "" {
		return nil, ErrBusy
	}
	ctx, cancel := context.WithCancel(context.Background())
	m.busy, m.cancel, m.dropped = app, cancel, false
	return &Slot{m: m, app: app, ctx: ctx, cancel: cancel}, nil
}

// Release frees a slot that never started; after Start it does nothing.
func (s *Slot) Release() {
	if s.started {
		return
	}
	s.cancel()
	s.m.mu.Lock()
	defer s.m.mu.Unlock()
	s.m.busy, s.m.cancel = "", nil
}

// Start runs in the background, detached from any request, bounded by limits.
func (s *Slot) Start(id, owner string, client *http.Client, target Target, limits Limits) Status {
	limits = limits.Clamp()
	m := s.m
	m.mu.Lock()
	defer m.mu.Unlock()
	s.started = true
	st := Status{
		ID: id, State: StateRunning, URL: target.URL(), Domain: target.Domain, Owner: owner,
		Limits: limits, StartedAt: time.Now().UTC(),
	}
	if !m.dropped {
		m.runs[s.app] = st
	}
	go func() {
		defer s.cancel()
		defer client.CloseIdleConnections()
		res := Run(s.ctx, client, target, limits)
		m.mu.Lock()
		defer m.mu.Unlock()
		done := st
		done.State, done.Result = StateFinished, &res
		m.busy, m.cancel = "", nil
		if !m.dropped {
			m.runs[s.app] = done
		}
	}()
	return st
}

// expire removes old finished results; the caller holds mu.
func (m *Manager) expire() {
	maps.DeleteFunc(m.runs, func(_ string, st Status) bool {
		return st.State == StateFinished && time.Since(st.StartedAt) > resultTTL
	})
}

// Get returns the app's latest run.
func (m *Manager) Get(app string) (Status, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.expire()
	st, ok := m.runs[app]
	return st, ok
}

// Cancel stops the app's run and reports whether one was running.
func (m *Manager) Cancel(app string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.busy != app || m.cancel == nil {
		return false
	}
	m.cancel()
	return true
}

// Drop cancels the app's run and forgets its result.
func (m *Manager) Drop(app string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.busy == app && m.cancel != nil {
		m.dropped = true
		m.cancel()
	}
	delete(m.runs, app)
}
