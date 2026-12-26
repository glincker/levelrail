// Package nodemove runs persisted, resumable moves of apps and databases
// between nodes, and node drains built on those moves. Every phase is
// idempotent and recorded before the next starts, so a restart resumes.
package nodemove

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/eventhook/eventtypes"
	"github.com/glincker/levelrail/internal/store"
)

// Phases of a move, in order. Stateless moves skip stop_source and
// copy_volumes, stateful ones skip stop_old (the source is already stopped).
const (
	PhasePreflight   = "preflight"
	PhasePrepull     = "prepull"
	PhaseStopSource  = "stop_source"
	PhaseCopyVolumes = "copy_volumes"
	PhasePlace       = "place"
	PhaseVerify      = "verify"
	PhaseStopOld     = "stop_old"
	PhaseFinalize    = "finalize"
	PhaseRollback    = "rollback"
	PhaseDone        = "done"
)

// Step outcomes recorded in a move's history.
const (
	OutcomeOK      = "ok"
	OutcomeRetry   = "retry"
	OutcomeFailed  = "failed"
	OutcomeWaiting = "waiting"
)

// Store is the persistence the runner needs; *store.DB satisfies it.
type Store interface {
	CreateNodeMove(ctx context.Context, m store.NodeMove) error
	SaveNodeMove(ctx context.Context, m store.NodeMove) error
	GetNodeMove(ctx context.Context, id string) (store.NodeMove, error)
	ListNodeMoves(ctx context.Context, f store.NodeMoveFilter) ([]store.NodeMove, error)
	CreateNodeDrain(ctx context.Context, d store.NodeDrain) error
	SaveNodeDrain(ctx context.Context, d store.NodeDrain) error
	GetNodeDrain(ctx context.Context, id string) (store.NodeDrain, error)
	ListNodeDrains(ctx context.Context, nodeID string, limit int) ([]store.NodeDrain, error)
}

// Executor performs the side effects of each phase against the platform.
// Every method must be idempotent: a crash between an action and the
// phase save replays the action.
type Executor interface {
	TargetExecutor
	// Preflight refuses a move that cannot work (wrap with Permanent) and
	// prepares dependencies such as a database's mesh endpoint.
	Preflight(ctx context.Context, m store.NodeMove) error
	// PrePull pulls the resource's image onto the target before the source
	// stops. It is best effort: an error is recorded and the move goes on,
	// because placing the resource pulls the image anyway. The exception is
	// ErrImageUndelivered, which is retried and then fails the move. The detail
	// says what happened, e.g. a skip reason.
	PrePull(ctx context.Context, m store.NodeMove) (detail string, err error)
	// Stop suspends the resource and removes its containers from nodeID.
	Stop(ctx context.Context, kind, name, nodeID string) error
	CopyVolume(ctx context.Context, fromNodeID, toNodeID, volume string) error
	Place(ctx context.Context, kind, name, nodeID string) error
	Resume(ctx context.Context, kind, name string) error
	// Ready reports whether the resource runs and passes readiness on
	// nodeID, judged only on observations made after since. A container listed in
	// stale was there before the move and never counts.
	Ready(ctx context.Context, kind, name, nodeID string, since time.Time, stale []string) (bool, string, error)
	// RemoveFrom removes the resource's containers from nodeID only.
	RemoveFrom(ctx context.Context, kind, name, nodeID string) error
	// Finalize runs after a verified move, e.g. restarting a database's dependents.
	Finalize(ctx context.Context, m store.NodeMove) error
}

// StopGuard is an Executor that checks again right before a stateful source stops, because
// pulling the image can take long enough for the preflight answer to go stale.
type StopGuard interface {
	BeforeStop(ctx context.Context, m store.NodeMove) error
}

// Config tunes the runner; ConfigFromEnv reads it from APP_NODE_MOVE_*.
type Config struct {
	VerifyTimeout time.Duration
	MaxAttempts   int
	Interval      time.Duration
	// SweepInterval is how often expired safety copies are looked for.
	SweepInterval time.Duration
}

// ConfigFromEnv reads APP_NODE_MOVE_VERIFY_TIMEOUT, APP_NODE_MOVE_MAX_ATTEMPTS,
// APP_NODE_MOVE_INTERVAL and APP_NODE_MOVE_SWEEP_INTERVAL, falling back to defaults on unset or invalid values.
func ConfigFromEnv(lookup func(string) (string, bool)) Config {
	cfg := Config{VerifyTimeout: 5 * time.Minute, MaxAttempts: 5, Interval: 3 * time.Second, SweepInterval: time.Hour}
	if v, ok := lookup("APP_NODE_MOVE_VERIFY_TIMEOUT"); ok {
		if d, err := time.ParseDuration(v); err == nil && d > 0 {
			cfg.VerifyTimeout = d
		}
	}
	if v, ok := lookup("APP_NODE_MOVE_MAX_ATTEMPTS"); ok {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			cfg.MaxAttempts = n
		}
	}
	if v, ok := lookup("APP_NODE_MOVE_INTERVAL"); ok {
		if d, err := time.ParseDuration(v); err == nil && d > 0 {
			cfg.Interval = d
		}
	}
	if v, ok := lookup("APP_NODE_MOVE_SWEEP_INTERVAL"); ok {
		if d, err := time.ParseDuration(v); err == nil && d > 0 {
			cfg.SweepInterval = d
		}
	}
	return cfg
}

type permanentError struct{ err error }

func (e *permanentError) Error() string { return e.err.Error() }
func (e *permanentError) Unwrap() error { return e.err }

// ErrImageUndelivered means the image has no registry and did not reach the target, so the source must keep serving.
var ErrImageUndelivered = errors.New("the image could not be sent to the target node")

// Permanent marks err as not worth retrying.
func Permanent(err error) error {
	if err == nil {
		return nil
	}
	return &permanentError{err: err}
}

// IsPermanent reports whether err was marked with Permanent.
func IsPermanent(err error) bool {
	var p *permanentError
	return errors.As(err, &p)
}

// Runner advances moves and drains.
type Runner struct {
	store  Store
	exec   Executor
	drains DrainPlanner
	cfg    Config
	logger *slog.Logger
	now    func() time.Time
	newID  func(prefix string) (string, error)
	kick   chan struct{}
	// mu serializes cancel requests with the saves of a running move.
	mu         sync.Mutex
	interrupts map[string]context.CancelFunc
	// meters holds the running volume copies by move ID, in memory only.
	meters sync.Map
	// nextSweep is only touched by Tick, which never runs twice at once.
	nextSweep time.Time
	notify    func(Event)
}

// Option configures a Runner.
type Option func(*Runner)

// WithClock overrides time.Now, for tests.
func WithClock(now func() time.Time) Option { return func(r *Runner) { r.now = now } }

// WithIDs overrides ID generation, for tests.
func WithIDs(f func(prefix string) (string, error)) Option { return func(r *Runner) { r.newID = f } }

// WithDrainPlanner enables drains.
func WithDrainPlanner(p DrainPlanner) Option { return func(r *Runner) { r.drains = p } }

// NewRunner builds a Runner.
func NewRunner(s Store, exec Executor, cfg Config, logger *slog.Logger, opts ...Option) *Runner {
	if logger == nil {
		logger = slog.Default()
	}
	r := &Runner{store: s, exec: exec, cfg: cfg, logger: logger, now: time.Now, newID: randomID, kick: make(chan struct{}, 1), interrupts: map[string]context.CancelFunc{}}
	for _, o := range opts {
		o(r)
	}
	return r
}

// Request starts one move.
type Request struct {
	Kind       string
	Resource   string
	FromNodeID string
	ToNodeID   string
	Volumes    []string
	DrainID    string
}

// Start records a new move and wakes the runner. It fails with
// store.ErrNodeMoveInProgress when the resource is already moving.
func (r *Runner) Start(ctx context.Context, req Request) (store.NodeMove, error) {
	if req.FromNodeID == req.ToNodeID {
		return store.NodeMove{}, Permanent(fmt.Errorf("%s %q is already on that node", req.Kind, req.Resource))
	}
	id, err := r.newID("mv")
	if err != nil {
		return store.NodeMove{}, err
	}
	now := r.stamp()
	m := store.NodeMove{
		ID: id, Kind: req.Kind, Resource: req.Resource, FromNodeID: req.FromNodeID, ToNodeID: req.ToNodeID,
		Stateful: req.Kind == store.NodeMoveKindDatabase || len(req.Volumes) > 0, Volumes: req.Volumes,
		Phase: PhasePreflight, Status: store.NodeMoveStatusRunning, DrainID: req.DrainID, StartedAt: now, UpdatedAt: now,
	}
	if err := r.store.CreateNodeMove(ctx, m); err != nil {
		return store.NodeMove{}, err
	}
	r.emitMove(eventtypes.MoveStarted, m)
	r.Kick()
	return m, nil
}

// Kick wakes Run without waiting for the next interval.
func (r *Runner) Kick() {
	select {
	case r.kick <- struct{}{}:
	default:
	}
}

// Run ticks until ctx is done. Running moves found at startup resume.
func (r *Runner) Run(ctx context.Context) {
	t := time.NewTicker(r.cfg.Interval)
	defer t.Stop()
	for {
		r.Tick(ctx)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		case <-r.kick:
		}
	}
}

// Tick advances every running move, then every running drain.
func (r *Runner) Tick(ctx context.Context) {
	moves, err := r.store.ListNodeMoves(ctx, store.NodeMoveFilter{Status: store.NodeMoveStatusRunning})
	if err != nil {
		r.logger.Error("nodemove: list running moves failed", slog.String("error", err.Error()))
	}
	for _, m := range moves {
		if _, err := r.Advance(ctx, m.ID); err != nil {
			r.logger.Error("nodemove: advance failed", slog.String("move_id", m.ID), slog.String("error", err.Error()))
		}
	}
	r.sweepSafetyCopies(ctx)
	if r.drains == nil {
		return
	}
	drains, err := r.store.ListNodeDrains(ctx, "", 0)
	if err != nil {
		r.logger.Error("nodemove: list running drains failed", slog.String("error", err.Error()))
		return
	}
	for _, d := range drains {
		if err := r.AdvanceDrain(ctx, d.ID); err != nil {
			r.logger.Error("nodemove: advance drain failed", slog.String("drain_id", d.ID), slog.String("node_id", d.NodeID), slog.String("error", err.Error()))
		}
	}
}

// maxPhasesPerAdvance bounds one Advance call so a tick cannot spin.
const maxPhasesPerAdvance = 10

// Advance runs phases of one move until it waits, finishes, or a phase
// needs a retry. It returns the persisted move.
func (r *Runner) Advance(ctx context.Context, id string) (store.NodeMove, error) {
	var m store.NodeMove
	for range maxPhasesPerAdvance {
		var stepCtx context.Context
		var err error
		m, stepCtx, err = r.begin(ctx, id)
		if err != nil || m.Status != store.NodeMoveStatusRunning {
			return m, err
		}
		before, progressed := m.Phase, false
		if !cancelable(before) || !CancelRequested(m) {
			progressed = r.step(stepCtx, &m)
		}
		canceled, err := r.commit(ctx, &m, before, stepCtx.Err() != nil && ctx.Err() == nil)
		if err != nil {
			return m, err
		}
		// begin only hands out running moves, so an end is seen here exactly once.
		if m.Status != store.NodeMoveStatusRunning {
			r.emitMove(endType(m), m)
		}
		if !progressed && !canceled {
			break
		}
	}
	return m, nil
}

// step executes m's current phase once, mutating m. It reports whether
// the phase completed and the next one may run immediately.
func (r *Runner) step(ctx context.Context, m *store.NodeMove) bool {
	switch m.Phase {
	case PhasePreflight:
		return r.preflight(ctx, m)
	case PhasePrepull:
		detail, err := r.exec.PrePull(ctx, *m)
		if g, ok := r.exec.(StopGuard); ok && m.Stateful {
			// Still in prepull, so a refusal ends the move with nothing touched.
			if gerr := g.BeforeStop(ctx, *m); gerr != nil {
				return r.do(m, gerr, PhasePrepull)
			}
		}
		if errors.Is(err, ErrImageUndelivered) {
			return r.do(m, err, PhasePrepull)
		}
		if err != nil {
			r.record(m, PhasePrepull, OutcomeFailed, "image not pre-pulled, the target pulls it on start: "+err.Error())
			m.Phase, m.Attempts = r.afterPreflight(m), 0
			return true
		}
		r.record(m, PhasePrepull, OutcomeOK, detail)
		m.Phase, m.Attempts = r.afterPreflight(m), 0
		return true
	case PhaseStopSource:
		if l, ok := r.logical(m); ok {
			return r.pause(ctx, m, l)
		}
		return r.do(m, r.exec.Stop(ctx, m.Kind, m.Resource, m.FromNodeID), PhaseCopyVolumes)
	case PhaseCopyVolumes:
		if l, ok := r.logical(m); ok {
			return r.dump(ctx, m, l)
		}
		return r.copyVolumes(ctx, m)
	case PhasePlace:
		return r.place(ctx, m)
	case PhaseVerify:
		return r.verify(ctx, m)
	case PhaseRestore:
		l, ok := r.logical(m)
		if !ok {
			return r.do(m, Permanent(errors.New("this control plane cannot restore the dump")), PhaseFinalize)
		}
		return r.do(m, l.RestoreTarget(ctx, *m), PhaseFinalize)
	case PhaseStopOld:
		return r.do(m, r.exec.RemoveFrom(ctx, m.Kind, m.Resource, m.FromNodeID), PhaseFinalize)
	case PhaseFinalize:
		if err := errors.Join(r.resumeClients(ctx, m), r.exec.Finalize(ctx, *m)); err != nil {
			// The move itself is verified; a dependent restart failing must not undo it.
			r.record(m, PhaseFinalize, OutcomeFailed, err.Error())
			m.Error = "moved, but follow-up failed: " + err.Error()
		} else {
			r.record(m, PhaseFinalize, OutcomeOK, keptSourceNote(*m))
		}
		r.discardDump(m)
		r.finish(m, store.NodeMoveStatusSucceeded)
		return false
	case PhaseRollback:
		return r.rollback(ctx, m)
	default:
		r.fail(m, store.NodeMoveStatusFailed, "unknown phase "+m.Phase)
		return false
	}
}

// SourceCopyNote says where a finished move left the old data and how to remove it.
func SourceCopyNote(fromNodeID string, volumes []string) string {
	if len(volumes) == 0 {
		return ""
	}
	names := strings.Join(volumes, " ")
	if fromNodeID == "" {
		return "old copy kept on the control plane server in volume(s) " + names +
			"; nothing deletes it, use the \"Remove old copy\" button on this move in the dashboard once the new copy is good"
	}
	return "old copy kept on node " + fromNodeID + " in volume(s) " + names +
		"; nothing deletes it, run `docker volume rm " + names + "` on that server once the new copy is good"
}

func keptSourceNote(m store.NodeMove) string {
	if !m.Stateful {
		return ""
	}
	return SourceCopyNote(m.FromNodeID, m.Volumes)
}

func (r *Runner) afterPreflight(m *store.NodeMove) string {
	if m.Stateful {
		return PhaseStopSource
	}
	return PhasePlace
}

// do records the outcome of a phase action and moves to next on success.
// A failure retries until MaxAttempts, then rolls back (or fails outright
// in preflight, where nothing has changed yet).
func (r *Runner) do(m *store.NodeMove, err error, next string) bool {
	if err == nil {
		r.record(m, m.Phase, OutcomeOK, "")
		m.Phase, m.Attempts = next, 0
		return true
	}
	m.Attempts++
	if !IsPermanent(err) && m.Attempts < r.cfg.MaxAttempts {
		r.record(m, m.Phase, OutcomeRetry, err.Error())
		return false
	}
	r.record(m, m.Phase, OutcomeFailed, err.Error())
	// Nothing has been touched yet in these phases, so there is nothing to roll back.
	if m.Phase == PhasePreflight || m.Phase == PhasePrepull {
		r.fail(m, store.NodeMoveStatusFailed, err.Error())
		return false
	}
	m.Error = fmt.Sprintf("%s failed: %s", m.Phase, err.Error())
	m.Phase, m.Attempts = PhaseRollback, 0
	return true
}

func (r *Runner) place(ctx context.Context, m *store.NodeMove) bool {
	if err := r.exec.Place(ctx, m.Kind, m.Resource, m.ToNodeID); err != nil {
		return r.do(m, err, PhaseVerify)
	}
	now := r.now().UTC()
	m.PlacedAt = now.Format(time.RFC3339Nano)
	if m.Stateful {
		if err := r.exec.Resume(ctx, m.Kind, m.Resource); err != nil {
			return r.do(m, fmt.Errorf("resume on target: %w", err), PhaseVerify)
		}
	}
	m.VerifyDeadline = now.Add(r.cfg.VerifyTimeout).Format(time.RFC3339Nano)
	return r.do(m, nil, PhaseVerify)
}

func (r *Runner) verify(ctx context.Context, m *store.NodeMove) bool {
	since, _ := time.Parse(time.RFC3339Nano, m.PlacedAt)
	ready, reason, err := r.exec.Ready(ctx, m.Kind, m.Resource, m.ToNodeID, since, recorded(*m, stalePrefix))
	if err != nil {
		return r.do(m, fmt.Errorf("check readiness: %w", err), r.afterVerify(m))
	}
	if ready {
		return r.do(m, nil, r.afterVerify(m))
	}
	deadline, _ := time.Parse(time.RFC3339Nano, m.VerifyDeadline)
	if !r.now().Before(deadline) {
		if reason == "" {
			reason = "no ready report from the target node"
		}
		return r.do(m, Permanent(fmt.Errorf("not ready on the target node within %s: %s", r.cfg.VerifyTimeout, reason)), r.afterVerify(m))
	}
	if last := lastStep(m); last == nil || last.Phase != PhaseVerify || last.Outcome != OutcomeWaiting || last.Message != reason {
		r.record(m, PhaseVerify, OutcomeWaiting, reason)
	}
	return false
}

func (r *Runner) afterVerify(m *store.NodeMove) string {
	if _, ok := r.logical(m); ok {
		return PhaseRestore
	}
	if m.Stateful {
		return PhaseFinalize
	}
	return PhaseStopOld
}

// rollback returns the resource to its source node. Stateful sources were
// stopped but never modified (copies only read them), so resuming there
// restores the pre-move data. The target is cleaned up only after that.
func (r *Runner) rollback(ctx context.Context, m *store.NodeMove) bool {
	if at, ok := restoredAt(*m); ok {
		return r.cleanUpTarget(ctx, m, at)
	}
	placed := m.PlacedAt != ""
	var err error
	switch {
	case m.Stateful && placed:
		if err = r.exec.Stop(ctx, m.Kind, m.Resource, m.ToNodeID); err == nil {
			if err = r.exec.Place(ctx, m.Kind, m.Resource, m.FromNodeID); err == nil {
				err = r.exec.Resume(ctx, m.Kind, m.Resource)
			}
		}
	case m.Stateful:
		err = r.exec.Resume(ctx, m.Kind, m.Resource)
	case placed:
		if err = r.exec.Place(ctx, m.Kind, m.Resource, m.FromNodeID); err == nil {
			err = r.exec.RemoveFrom(ctx, m.Kind, m.Resource, m.ToNodeID)
		}
	}
	if err == nil {
		err = r.resumeClients(ctx, m)
	}
	if err == nil {
		r.discardDump(m)
		m.Attempts = 0
		r.record(m, PhaseRollback, OutcomeWaiting, restoredMessage)
		return false
	}
	m.Attempts++
	if m.Attempts < r.cfg.MaxAttempts {
		r.record(m, PhaseRollback, OutcomeRetry, err.Error())
		return false
	}
	r.record(m, PhaseRollback, OutcomeFailed, err.Error())
	r.fail(m, store.NodeMoveStatusFailed, m.Error+"; rollback also failed, check the resource by hand: "+err.Error())
	return false
}

func (r *Runner) fail(m *store.NodeMove, status, msg string) {
	m.Error = msg
	r.finish(m, status)
}

func (r *Runner) finish(m *store.NodeMove, status string) {
	m.Status = status
	m.Phase = PhaseDone
	m.FinishedAt = r.stamp()
}

func (r *Runner) record(m *store.NodeMove, phase, outcome, msg string) {
	m.Steps = append(m.Steps, store.NodeMoveStep{Phase: phase, Outcome: outcome, Message: msg, At: r.stamp()})
	for len(m.Steps) > maxSteps {
		// Pinned steps are saved state the move or the operator still needs.
		i := keepSteps
		for i < len(m.Steps)-1 && pinned(m.Steps[i]) {
			i++
		}
		m.Steps = append(m.Steps[:i:i], m.Steps[i+1:]...)
	}
}

// maxSteps caps history so a long verify wait cannot grow the row unbounded.
const maxSteps = 50

// keepSteps is how much of the start of the history is never trimmed.
const keepSteps = 10

func lastStep(m *store.NodeMove) *store.NodeMoveStep {
	if len(m.Steps) == 0 {
		return nil
	}
	return &m.Steps[len(m.Steps)-1]
}

func (r *Runner) stamp() string { return r.now().UTC().Format(time.RFC3339Nano) }
