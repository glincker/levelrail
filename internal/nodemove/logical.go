package nodemove

import (
	"context"
	"errors"
	"strings"

	"github.com/glincker/levelrail/internal/store"
)

// How a stateful move carries data to the target.
const (
	MethodVolumeCopy = "volume_copy"
	MethodLogical    = "logical_dump_restore"
)

// PhaseRestore loads the dump into the verified empty target and checks its counts.
const PhaseRestore = "restore"

const (
	methodPrefix = "method: "
	pausedPrefix = "pausing apps: "
)

// LogicalExecutor is an Executor that can also move data by dump and restore,
// used when raw volume files are not portable between the two nodes.
type LogicalExecutor interface {
	// Method picks how m carries its data. A Permanent error refuses the move.
	Method(ctx context.Context, m store.NodeMove) (string, error)
	// Clients lists the running apps that write to the resource.
	Clients(ctx context.Context, m store.NodeMove) ([]string, error)
	PauseClients(ctx context.Context, apps []string) error
	ResumeClients(ctx context.Context, apps []string) error
	// DumpSource dumps the still running source; a finished dump is kept on replay.
	DumpSource(ctx context.Context, m store.NodeMove) error
	// SetAside copies files already in the target's data volume to a volume named
	// after the move and returns that name, empty when there were none.
	SetAside(ctx context.Context, m store.NodeMove) (string, error)
	// WipeTarget empties the target's data volume.
	WipeTarget(ctx context.Context, m store.NodeMove) error
	// RestoreTarget loads the dump into the target and verifies it.
	RestoreTarget(ctx context.Context, m store.NodeMove) error
	DiscardDump(m store.NodeMove)
}

// MethodOf reads the method recorded at preflight, empty before that.
func MethodOf(m store.NodeMove) string {
	// ref: da8c31459d12
	for _, s := range m.Steps {
		if s.Phase == PhasePreflight && strings.HasPrefix(s.Message, methodPrefix) {
			return strings.TrimPrefix(s.Message, methodPrefix)
		}
	}
	return ""
}

// pausedClients returns the apps this move paused and whether the list was recorded.
func pausedClients(m store.NodeMove) ([]string, bool) {
	for _, s := range m.Steps {
		if s.Phase == PhaseStopSource && strings.HasPrefix(s.Message, pausedPrefix) {
			list := strings.TrimPrefix(s.Message, pausedPrefix)
			if list == "none" {
				return nil, true
			}
			return strings.Split(list, ","), true
		}
	}
	return nil, false
}

func (r *Runner) logical(m *store.NodeMove) (LogicalExecutor, bool) {
	if MethodOf(*m) != MethodLogical {
		return nil, false
	}
	l, ok := r.exec.(LogicalExecutor)
	return l, ok
}

func (r *Runner) preflight(ctx context.Context, m *store.NodeMove) bool {
	err := r.exec.Preflight(ctx, *m)
	l, ok := r.exec.(LogicalExecutor)
	if err != nil || !ok || !m.Stateful {
		return r.do(m, err, PhasePrepull)
	}
	method, err := l.Method(ctx, *m)
	if err != nil {
		return r.do(m, err, PhasePrepull)
	}
	r.record(m, PhasePreflight, OutcomeOK, methodPrefix+method)
	m.Phase, m.Attempts = PhasePrepull, 0
	return true
}

// pause records the app list before stopping any, so a replay can still resume them.
func (r *Runner) pause(ctx context.Context, m *store.NodeMove, l LogicalExecutor) bool {
	apps, recorded := pausedClients(*m)
	if !recorded {
		apps, err := l.Clients(ctx, *m)
		if err != nil {
			return r.do(m, err, PhaseCopyVolumes)
		}
		list := "none"
		if len(apps) > 0 {
			list = strings.Join(apps, ",")
		}
		r.record(m, PhaseStopSource, OutcomeWaiting, pausedPrefix+list)
		return true
	}
	return r.do(m, l.PauseClients(ctx, apps), PhaseCopyVolumes)
}

// dump takes the dump while the source runs, stops it, then empties the target.
func (r *Runner) dump(ctx context.Context, m *store.NodeMove, l LogicalExecutor) bool {
	err := l.DumpSource(ctx, *m)
	if err == nil {
		err = r.exec.Stop(ctx, m.Kind, m.Resource, m.FromNodeID)
	}
	if err == nil {
		var saveFirst bool
		if saveFirst, err = r.emptyTarget(ctx, m, l); saveFirst {
			return true
		}
	}
	return r.do(m, err, PhasePlace)
}

// resumeClients restarts what pause stopped. It is a no-op for other moves.
func (r *Runner) resumeClients(ctx context.Context, m *store.NodeMove) error {
	l, ok := r.logical(m)
	if !ok {
		return nil
	}
	apps, _ := pausedClients(*m)
	if len(apps) == 0 {
		return nil
	}
	if err := l.ResumeClients(ctx, apps); err != nil {
		return errors.Join(errors.New("restart paused apps "+strings.Join(apps, ", ")), err)
	}
	return nil
}

func (r *Runner) discardDump(m *store.NodeMove) {
	if l, ok := r.logical(m); ok {
		l.DiscardDump(*m)
	}
}
