package nodemove

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/glincker/levelrail/internal/store"
)

const (
	// cancelPrefix marks the saved request, so a restart still honors it.
	cancelPrefix    = "cancel requested"
	canceledMessage = "canceled before the new copy took over"
)

// CancelRefusedError means a move can no longer be canceled.
type CancelRefusedError struct{ Reason string }

func (e *CancelRefusedError) Error() string { return e.Reason }

// CancelRequested reports whether someone asked to cancel m.
func CancelRequested(m store.NodeMove) bool {
	// ref: cc214fd6087b
	return slices.ContainsFunc(m.Steps, isCancelStep)
}

func isCancelStep(s store.NodeMoveStep) bool { return strings.HasPrefix(s.Message, cancelPrefix) }

// cancelable reports whether the resource still belongs to the source in phase.
func cancelable(phase string) bool {
	return untouched(phase) || phase == PhaseStopSource || phase == PhaseCopyVolumes
}

// untouched phases run before the source is stopped.
func untouched(phase string) bool { return phase == PhasePreflight || phase == PhasePrepull }

// Cancel asks the runner to stop a move and give the resource back to its
// source. Only the request is saved here: the runner owns the phase. It fails
// with *CancelRefusedError once the new copy may have been placed.
func (r *Runner) Cancel(ctx context.Context, id string) (store.NodeMove, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	m, err := r.store.GetNodeMove(ctx, id)
	if err != nil {
		return m, fmt.Errorf("nodemove: load %s: %w", id, err)
	}
	switch {
	case m.Status != store.NodeMoveStatusRunning:
		return m, &CancelRefusedError{Reason: "this move already ended (" + m.Status + ")"}
	case CancelRequested(m):
		return m, nil
	case m.Phase == PhaseRollback:
		return m, &CancelRefusedError{Reason: "this move is already going back to the source node"}
	case !cancelable(m.Phase):
		return m, &CancelRefusedError{Reason: "too late to cancel: the new copy is already taking over"}
	}
	r.record(&m, m.Phase, OutcomeWaiting, cancelPrefix)
	m.UpdatedAt = r.stamp()
	if err := r.store.SaveNodeMove(ctx, m); err != nil {
		return m, fmt.Errorf("nodemove: save cancel of %s: %w", id, err)
	}
	if stop := r.interrupts[id]; stop != nil {
		stop()
	}
	r.Kick()
	return m, nil
}

// begin loads the move and a context for its next phase. Cancel may cut only
// the long phases short, a source stop always runs to its end.
func (r *Runner) begin(ctx context.Context, id string) (store.NodeMove, context.Context, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	m, err := r.store.GetNodeMove(ctx, id)
	if err != nil {
		return m, ctx, fmt.Errorf("nodemove: load %s: %w", id, err)
	}
	if m.Status != store.NodeMoveStatusRunning || (m.Phase != PhasePrepull && m.Phase != PhaseCopyVolumes) {
		return m, ctx, nil
	}
	stepCtx, stop := context.WithCancel(ctx)
	r.interrupts[id] = stop
	return m, stepCtx, nil
}

// commit saves what a phase did. Under the same lock as Cancel, it turns the
// move around when a cancel arrived meanwhile, so an accepted cancel can never
// be followed by a place. It reports whether the move was turned around.
func (r *Runner) commit(ctx context.Context, m *store.NodeMove, before string, interrupted bool) (bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if stop := r.interrupts[m.ID]; stop != nil {
		stop()
		delete(r.interrupts, m.ID)
	}
	turned := false
	if cancelable(before) {
		saved, err := r.store.GetNodeMove(ctx, m.ID)
		if err != nil {
			return false, fmt.Errorf("nodemove: reload %s after %s: %w", m.ID, before, err)
		}
		turned = r.turnAround(m, saved, before, interrupted)
	}
	m.UpdatedAt = r.stamp()
	if err := r.store.SaveNodeMove(ctx, *m); err != nil {
		return false, fmt.Errorf("nodemove: save %s after %s: %w", m.ID, before, err)
	}
	return turned, nil
}

func (r *Runner) turnAround(m *store.NodeMove, saved store.NodeMove, before string, interrupted bool) bool {
	i := slices.IndexFunc(saved.Steps, isCancelStep)
	if i < 0 {
		return false
	}
	if last := lastStep(m); interrupted && last != nil && last.Phase == before && (last.Outcome == OutcomeRetry || last.Outcome == OutcomeFailed) {
		// The interrupt caused this error, so it would only mislead the reader.
		m.Steps = m.Steps[:len(m.Steps)-1]
	}
	if !CancelRequested(*m) {
		m.Steps = append(m.Steps, saved.Steps[i])
	}
	if m.Status != store.NodeMoveStatusRunning && !interrupted {
		return false
	}
	m.Status, m.FinishedAt, m.Error, m.Attempts = store.NodeMoveStatusRunning, "", canceledMessage, 0
	if untouched(before) {
		// Resuming here would start a resource its owner had stopped before the move.
		r.record(m, PhaseRollback, OutcomeOK, "nothing had changed yet")
		r.finish(m, store.NodeMoveStatusRolledBack)
		return true
	}
	m.Phase = PhaseRollback
	return true
}
