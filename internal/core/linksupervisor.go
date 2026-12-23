//go:build !windows

package core

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"path/filepath"
	"slices"
	"sync"
	"time"

	api "github.com/glincker/levelrail/coreapi"
	"github.com/glincker/levelrail/coreapi/corev1"
)

var errLinkUpdateNeeded = errors.New("engine is too old for linking")

// LinkSupervisor runs the engine binary a second time in the link role. It is separate from the
// decider process, so neither can stop the other, and it runs only while enabled, wanted and backed.
type LinkSupervisor struct {
	cfg    LinkConfig
	dir    string
	logger *slog.Logger

	mu      sync.Mutex
	status  LinkRoleStatus
	enabled bool
	needed  bool
	path    string
	backend LinkBackend
	// gen names the process that may run: it moves with the backend and whenever the role stops being wanted,
	// so a quick off and on can never keep the old process.
	gen     int
	client  *linkClient
	changed chan struct{}
	launch  func(context.Context, LinkConfig, string, []byte, ...string) (*engineProc, error)
}

// NewLinkSupervisor prepares the link role; dataDir holds its private directory.
func NewLinkSupervisor(cfg LinkConfig, dataDir string, logger *slog.Logger) *LinkSupervisor {
	// ref: 5960f0080855
	s := &LinkSupervisor{cfg: cfg, dir: filepath.Join(dataDir, "core-link"), logger: logger, enabled: cfg.Enabled, changed: make(chan struct{}), launch: launchCaged}
	s.status = LinkRoleStatus{State: StateAbsent, MinVersion: MinLinkEngineVersion, Since: time.Now()}
	s.settle()
	return s
}

// Status returns the current snapshot; it is safe on a nil role.
func (s *LinkSupervisor) Status() LinkRoleStatus {
	if s == nil {
		return LinkRoleStatus{State: StateAbsent, MinVersion: MinLinkEngineVersion}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	out := s.status
	out.Enabled = s.enabled
	return out
}

// Core returns the running link role, or a typed unavailable error. It is safe on a nil role.
func (s *LinkSupervisor) Core() (api.LinkCore, error) {
	if s == nil {
		return nil, errLinkUnavailable(StateAbsent)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.client == nil || s.status.State != StateReady || !s.wantedLocked() {
		return nil, errLinkUnavailable(s.status.State)
	}
	return s.client, nil
}

// SetEnabled turns linking on or off; off stops the process at once.
func (s *LinkSupervisor) SetEnabled(on bool) {
	s.update(func() { s.enabled = on && s.cfg.Engine.Mode != ModeOff })
}

// SetNeeded says whether any link or invitation exists; without one no process or listener runs.
func (s *LinkSupervisor) SetNeeded(needed bool) { s.update(func() { s.needed = needed }) }

// SetBackend installs the server side; without one the role never starts.
func (s *LinkSupervisor) SetBackend(b LinkBackend) { s.update(func() { s.backend = b; s.gen++ }) }

func (s *LinkSupervisor) update(fn func()) {
	if s == nil {
		return
	}
	s.mu.Lock()
	was := s.wantedLocked()
	fn()
	if was && !s.wantedLocked() {
		s.gen++
	}
	close(s.changed)
	s.changed = make(chan struct{})
	s.mu.Unlock()
	s.settle()
}

func (s *LinkSupervisor) wantedLocked() bool {
	return s.enabled && s.needed && s.backend != nil && s.path != ""
}

// settle shows why the role is not running whenever it is not meant to run.
func (s *LinkSupervisor) settle() {
	s.mu.Lock()
	defer s.mu.Unlock()
	switch {
	case s.wantedLocked():
	case !s.enabled:
		s.setLocked(StateDisabled, "")
	case s.path == "":
		s.setLocked(StateAbsent, "")
	default:
		s.setLocked(StateIdle, "")
	}
}

func (s *LinkSupervisor) setLocked(st State, ver string) bool {
	moved := st != s.status.State
	if moved {
		s.status.Since = time.Now()
	}
	s.status.State, s.status.EngineVersion = st, ver
	return moved
}

// set records a running process's state; once the role is no longer wanted settle's answer stays.
func (s *LinkSupervisor) set(st State, ver string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.wantedLocked() && s.setLocked(st, ver)
}

func (s *LinkSupervisor) snapshot() (bool, int, <-chan struct{}) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.wantedLocked(), s.gen, s.changed
}

// Run blocks until ctx ends; path is the engine binary, empty when none is installed.
func (s *LinkSupervisor) Run(ctx context.Context, path string) {
	// A killed server can leave processes behind, even when linking is off now.
	sweepLinkTree(s.dir, s.cfg.Engine.StopGrace)
	if s.cfg.Engine.Mode == ModeOff {
		return
	}
	s.update(func() { s.path = path })
	backoff := s.cfg.Engine.BackoffBase
	for ctx.Err() == nil {
		wanted, gen, changed := s.snapshot()
		if !wanted {
			backoff = s.cfg.Engine.BackoffBase
			select {
			case <-ctx.Done():
			case <-changed:
			}
			continue
		}
		began := time.Now()
		err := s.runWanted(ctx, gen, changed)
		// A stop signal can reach the child a moment before ctx is cancelled; do not call that a crash.
		if s.cfg.Engine.Shutdown != nil {
			select {
			case <-ctx.Done():
			case <-s.cfg.Engine.Shutdown:
				<-ctx.Done()
			case <-time.After(shutdownSettle):
			}
		}
		still, now, changed := s.snapshot()
		if ctx.Err() != nil || !still || now != gen {
			continue
		}
		s.logFailure(err)
		if time.Since(began) > s.cfg.Engine.BackoffMax {
			backoff = s.cfg.Engine.BackoffBase
		}
		select {
		case <-ctx.Done():
		case <-changed:
		case <-time.After(backoff):
		}
		backoff = min(backoff*2, s.cfg.Engine.BackoffMax)
	}
}

// runWanted runs one process and stops it as soon as it is no longer wanted or its backend changes.
func (s *LinkSupervisor) runWanted(ctx context.Context, gen int, changed <-chan struct{}) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	go func() {
		for {
			select {
			case <-ctx.Done():
				return
			case <-changed:
			}
			var wanted bool
			var now int
			if wanted, now, changed = s.snapshot(); !wanted || now != gen {
				cancel()
				return
			}
		}
	}()
	s.mu.Lock()
	backend := s.backend
	s.mu.Unlock()
	if backend == nil {
		return errLinkUnavailable(StateIdle)
	}
	return s.runOnce(ctx, backend)
}

func (s *LinkSupervisor) logFailure(err error) {
	st := StateRestarting
	switch {
	case errors.Is(err, ErrBadSignature), errors.Is(err, ErrNoSignature), errors.Is(err, ErrNoKey), errors.Is(err, ErrWritable), errors.Is(err, ErrUnreadable):
		st = StateUnverified
	case errors.Is(err, errPeerMismatch):
		st = StateVerificationFailed
	case errors.Is(err, errLinkIsolation):
		st = StateNotIsolated
	case errors.Is(err, errLinkUpdateNeeded):
		st = StateUpdateNeeded
	case errors.Is(err, errIncompatible):
		st = StateIncompatible
	}
	s.mu.Lock()
	s.status.Restarts++
	ver := s.status.EngineVersion
	s.mu.Unlock()
	// One line per state change: a retry loop must not fill the log.
	if s.set(st, ver) {
		attrs := []any{slog.String("state", string(st)), slog.String("version", ver)}
		if st == StateNotIsolated {
			attrs = append(attrs, slog.String("reason", err.Error()))
		}
		s.logger.Warn("link role is not available", attrs...)
	}
}

// checkLinkHello decides whether this process may ever see link state.
func checkLinkHello(h *corev1.HelloResponse) error {
	if h.GetProtocolMajor() != ProtocolMajor {
		return errIncompatible
	}
	offers := slices.ContainsFunc(h.GetServices(), func(n string) bool { return serviceKey(n) == api.LinkService })
	if h.GetProtocolMinor() < api.LinkMinProtocolMinor || h.GetRole() != api.RoleLink || !offers || !versionAtLeast(h.GetEngineVersion(), MinLinkEngineVersion) {
		return errLinkUpdateNeeded
	}
	return nil
}

// runOnce runs one link process from verification to exit.
func (s *LinkSupervisor) runOnce(ctx context.Context, backend LinkBackend) error {
	if s.cfg.Blocked != "" {
		return fmt.Errorf("%w: %s", errLinkIsolation, s.cfg.Blocked)
	}
	data, err := ReadVerified(s.enginePath(), s.cfg.Engine.Key)
	if err != nil {
		return err
	}
	s.set(StateStarting, "")
	p, err := s.launch(ctx, s.cfg, s.dir, data, EnvRole+"="+api.RoleLink)
	if err != nil {
		return err
	}
	defer p.stop()
	// The child's output is never logged in this role: it could hold link state.
	hello, err := p.awaitHello(ctx)
	if err != nil {
		if p.exitCode() == linkCageExit {
			return fmt.Errorf("%w: the process could not restrict itself", errLinkIsolation)
		}
		return err
	}
	ver := hello.GetEngineVersion()
	s.set(StateStarting, ver)
	if err := checkLinkHello(hello); err != nil {
		return err
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	att, err := openAttach(ctx, s.cfg, p.conn, backend)
	if err != nil {
		return err
	}
	served := make(chan struct{})
	go func() {
		defer close(served)
		// Losing the stream ends this process, so the reason does not matter here.
		_ = att.serve(ctx)
		cancel()
	}()
	// Host calls must have ended before the process is replaced.
	defer func() { cancel(); <-served }()

	start, err := backend.LinkStart(ctx)
	if err != nil {
		return err
	}
	start.Limits = s.cfg.limits()
	client := newLinkClient(p.conn, s.cfg.CallTimeout)
	if err := client.start(ctx, start); err != nil {
		return err
	}
	s.setClient(client)
	defer s.setClient(nil)
	if s.set(StateReady, ver) {
		s.logger.Info("link role ready", slog.String("version", ver))
	}
	return p.watch(ctx)
}

func (s *LinkSupervisor) enginePath() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.path
}

func (s *LinkSupervisor) setClient(c *linkClient) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.client = c
}
