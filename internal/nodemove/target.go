package nodemove

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

// TargetExecutor is the part of an Executor that keeps the target node clean
// before a stateful move and after a rollback.
type TargetExecutor interface {
	// TargetContainers lists IDs of the resource's containers on the target,
	// leaving out replicas that belong there without this move.
	TargetContainers(ctx context.Context, m store.NodeMove) ([]string, error)
	// MissingVolumes names the resource's volumes the target does not have yet.
	// A volume the node cannot be asked about is left out.
	MissingVolumes(ctx context.Context, m store.NodeMove) ([]string, error)
	// RemoveCreatedVolumes deletes volumes the move created on the target, and
	// fails without deleting one the source does not hold.
	RemoveCreatedVolumes(ctx context.Context, m store.NodeMove, volumes []string) error
	// RunningOn reports whether the resource has a running container on nodeID.
	RunningOn(ctx context.Context, kind, name, nodeID string) (bool, error)
}

// SafetyCopyKeeper removes safety copies once the operator's retention has passed.
type SafetyCopyKeeper interface {
	// SafetyCopyRetention is how long copies are kept; zero keeps them for good.
	SafetyCopyRetention(ctx context.Context) time.Duration
	// RemoveSafetyCopy fails unless the resource's live data is confirmed elsewhere.
	RemoveSafetyCopy(ctx context.Context, m store.NodeMove, volume string) error
}

// These messages double as saved state, so a replay after a crash reads them back.
const (
	stalePrefix       = "removing leftover containers on the target: "
	createdPrefix     = "volumes new on the target: "
	keptPrefix        = "earlier data on the target kept in volume: "
	removedCopyPrefix = "safety copy removed after its retention: "
	restoredMessage   = "placed back on the source node, waiting for it to run"
)

var pinnedPrefixes = []string{methodPrefix, pausedPrefix, stalePrefix, createdPrefix, keptPrefix, removedCopyPrefix, restoredMessage, cancelPrefix}

func pinned(s store.NodeMoveStep) bool {
	// ref: 06d4793bff43
	return slices.ContainsFunc(pinnedPrefixes, func(p string) bool { return strings.HasPrefix(s.Message, p) })
}

// recorded collects the comma separated names saved under prefix.
func recorded(m store.NodeMove, prefix string) []string {
	var out []string
	for _, s := range m.Steps {
		if list, ok := strings.CutPrefix(s.Message, prefix); ok {
			out = append(out, strings.Split(list, ",")...)
		}
	}
	return out
}

// SafetyCopy is the volume on the target holding data that was there before
// the move, empty when there was none or it has been removed.
func SafetyCopy(m store.NodeMove) string {
	kept := recorded(m, keptPrefix)
	if len(kept) == 0 || slices.Contains(recorded(m, removedCopyPrefix), kept[0]) {
		return ""
	}
	return kept[0]
}

// claimTarget stops what an earlier move left on the target and notes which
// volumes this move will create. It returns true when it recorded something
// that must be saved before the move acts on it.
func (r *Runner) claimTarget(ctx context.Context, m *store.NodeMove) (bool, error) {
	ids, err := r.exec.TargetContainers(ctx, *m)
	if err != nil {
		return false, fmt.Errorf("list containers on the target: %w", err)
	}
	known := recorded(*m, stalePrefix)
	fresh := slices.DeleteFunc(slices.Clone(ids), func(id string) bool { return slices.Contains(known, id) })
	if len(fresh) > 0 {
		r.record(m, m.Phase, OutcomeWaiting, stalePrefix+strings.Join(fresh, ","))
		return true, nil
	}
	if len(ids) > 0 {
		if err := r.removeFromTarget(ctx, m); err != nil {
			return false, err
		}
	}
	if len(recorded(*m, createdPrefix)) > 0 {
		return false, nil
	}
	missing, err := r.exec.MissingVolumes(ctx, *m)
	if err != nil {
		return false, fmt.Errorf("list volumes on the target: %w", err)
	}
	if len(missing) > 0 {
		r.record(m, m.Phase, OutcomeWaiting, createdPrefix+strings.Join(missing, ","))
		return true, nil
	}
	return false, nil
}

func (r *Runner) removeFromTarget(ctx context.Context, m *store.NodeMove) error {
	if err := r.exec.RemoveFrom(ctx, m.Kind, m.Resource, m.ToNodeID); err != nil {
		return fmt.Errorf("remove leftover containers on the target: %w", err)
	}
	return r.targetClear(ctx, m)
}

// targetClear fails when a container is on the target, where it would write to
// the volume the move is filling.
func (r *Runner) targetClear(ctx context.Context, m *store.NodeMove) error {
	ids, err := r.exec.TargetContainers(ctx, *m)
	if err != nil {
		return fmt.Errorf("list containers on the target: %w", err)
	}
	if len(ids) > 0 {
		return fmt.Errorf("a container of %s %q is still on the target node: %s", m.Kind, m.Resource, strings.Join(ids, ", "))
	}
	return nil
}

func (r *Runner) copyVolumes(ctx context.Context, m *store.NodeMove) bool {
	if l, ok := r.exec.(LogicalExecutor); ok {
		// Asked again because a move stored by an older version may carry a choice that is unsafe now.
		method, err := l.Method(ctx, *m)
		if err == nil && method != MethodVolumeCopy {
			err = Permanent(errors.New("the data files cannot be copied between these nodes, start the move again"))
		}
		if err != nil {
			return r.do(m, err, PhasePlace)
		}
	}
	saveFirst, err := r.claimTarget(ctx, m)
	if saveFirst {
		return true
	}
	if err != nil {
		return r.do(m, err, PhasePlace)
	}
	copyCtx, done := r.measure(ctx, m)
	defer done()
	for _, v := range m.Volumes {
		if err := r.exec.CopyVolume(copyCtx, m.FromNodeID, m.ToNodeID, v); err != nil {
			return r.do(m, fmt.Errorf("copy volume %s: %w", v, err), PhasePlace)
		}
	}
	return r.do(m, r.targetClear(ctx, m), PhasePlace)
}

// emptyTarget leaves the target volume empty. The safety copy is recorded
// before the wipe, so a replay never copies half wiped files over it.
func (r *Runner) emptyTarget(ctx context.Context, m *store.NodeMove, l LogicalExecutor) (saveFirst bool, err error) {
	if saveFirst, err = r.claimTarget(ctx, m); saveFirst || err != nil {
		return saveFirst, err
	}
	if len(recorded(*m, keptPrefix)) == 0 {
		name, err := l.SetAside(ctx, *m)
		if err != nil {
			return false, fmt.Errorf("keep the target's earlier data: %w", err)
		}
		if name != "" {
			r.record(m, m.Phase, OutcomeWaiting, keptPrefix+name)
			return true, nil
		}
	}
	if err := l.WipeTarget(ctx, *m); err != nil {
		return false, err
	}
	return false, r.targetClear(ctx, m)
}

func restoredAt(m store.NodeMove) (time.Time, bool) {
	for _, s := range m.Steps {
		if s.Phase == PhaseRollback && s.Message == restoredMessage {
			at, _ := time.Parse(time.RFC3339Nano, s.At)
			return at, true
		}
	}
	return time.Time{}, false
}

// cleanUpTarget ends a rollback. A container running on the source proves the
// reconcile pass that was still starting one on the target has ended, so what
// is removed here stays removed.
func (r *Runner) cleanUpTarget(ctx context.Context, m *store.NodeMove, since time.Time) bool {
	running, err := r.exec.RunningOn(ctx, m.Kind, m.Resource, m.FromNodeID)
	sourceUp := err == nil && running
	if !sourceUp && r.now().Before(since.Add(r.cfg.VerifyTimeout)) {
		return false
	}
	created := recorded(*m, createdPrefix)
	ids, err := r.exec.TargetContainers(ctx, *m)
	if err == nil && len(ids) > 0 {
		err = r.removeFromTarget(ctx, m)
	}
	if err == nil && len(created) > 0 {
		if sourceUp {
			err = r.exec.RemoveCreatedVolumes(ctx, *m, created)
		} else {
			err = Permanent(fmt.Errorf("volumes kept on the target because the source is not running yet: %s", strings.Join(created, ", ")))
		}
	}
	if err != nil {
		m.Attempts++
		if !IsPermanent(err) && m.Attempts < r.cfg.MaxAttempts {
			r.record(m, PhaseRollback, OutcomeRetry, err.Error())
			return false
		}
		r.record(m, PhaseRollback, OutcomeFailed, err.Error())
		m.Error += "; back on the source node, but the target was not fully cleaned up: " + err.Error()
	} else {
		r.record(m, PhaseRollback, OutcomeOK, "back on the source node")
	}
	r.finish(m, store.NodeMoveStatusRolledBack)
	return false
}

// sweepSafetyCopies removes copies older than the retention setting and records
// each removal on its move. It does nothing unless an operator set a retention.
func (r *Runner) sweepSafetyCopies(ctx context.Context) {
	keeper, ok := r.exec.(SafetyCopyKeeper)
	if !ok || r.now().Before(r.nextSweep) {
		return
	}
	r.nextSweep = r.now().Add(r.cfg.SweepInterval)
	keep := keeper.SafetyCopyRetention(ctx)
	if keep <= 0 {
		return
	}
	moves, err := r.store.ListNodeMoves(ctx, store.NodeMoveFilter{})
	if err != nil {
		r.logger.Error("nodemove: list moves for the safety copy sweep failed", slog.String("error", err.Error()))
		return
	}
	for _, m := range moves {
		volume := SafetyCopy(m)
		finished, perr := time.Parse(time.RFC3339Nano, m.FinishedAt)
		if volume == "" || perr != nil || r.now().Before(finished.Add(keep)) {
			continue
		}
		if err := keeper.RemoveSafetyCopy(ctx, m, volume); err != nil {
			r.logger.Warn("nodemove: safety copy kept", slog.String("move_id", m.ID), slog.String("volume", volume), slog.String("error", err.Error()))
			continue
		}
		r.record(&m, PhaseDone, OutcomeOK, removedCopyPrefix+volume)
		if err := r.store.SaveNodeMove(ctx, m); err != nil && !errors.Is(err, store.ErrNodeMoveNotFound) {
			r.logger.Error("nodemove: record safety copy removal failed", slog.String("move_id", m.ID), slog.String("error", err.Error()))
		}
		r.logger.Info("nodemove: safety copy removed", slog.String("move_id", m.ID), slog.String("node_id", m.ToNodeID), slog.String("volume", volume))
	}
}
