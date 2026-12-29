package models

import (
	"context"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/reconcile"
)

const (
	envCrashLoopExits    = "APP_MODEL_CRASH_LOOP_EXITS"
	defaultCrashExits    = 2
	reasonEngineCrashing = "EngineCrashing"
)

// EngineExits counts failed exits of engine containers since they were last
// ready. It is shared across reconcile passes.
type EngineExits struct {
	min int

	mu sync.Mutex
	m  map[string]engineExit
}

type engineExit struct {
	count    int
	finished time.Time
	cause    string
}

// NewEngineExits builds a tracker with the threshold from APP_MODEL_CRASH_LOOP_EXITS.
func NewEngineExits() *EngineExits {
	// ref: 905f58f025ff
	return &EngineExits{min: envInt(envCrashLoopExits, defaultCrashExits), m: map[string]engineExit{}}
}

// WithEngineExits reports an engine that keeps exiting instead of an endless start.
func WithEngineExits(e *EngineExits) Option { return func(c *Controller) { c.exits = e } }

func (e *EngineExits) note(container string, st docker.ExitState) {
	if st.Running || st.FinishedAt.IsZero() || (st.ExitCode == 0 && !st.OOMKilled) {
		return
	}
	cause := fmt.Sprintf("exit code %d", st.ExitCode)
	if st.OOMKilled {
		cause = "out of memory"
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	cur := e.m[container]
	if cur.finished.Equal(st.FinishedAt) {
		return
	}
	e.m[container] = engineExit{count: cur.count + 1, finished: st.FinishedAt, cause: cause}
}

func (e *EngineExits) clear(container string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	delete(e.m, container)
}

func (e *EngineExits) failing(container string) (engineExit, bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	x := e.m[container]
	return x, x.count > 0 && x.count >= e.min
}

func (c *Controller) noteExit(ctx context.Context, container string) {
	insp, ok := c.runtime.(docker.ExitStateInspector)
	if c.exits == nil || !ok {
		return
	}
	st, err := insp.InspectExitState(ctx, container)
	if err != nil {
		slog.Warn("models: inspect engine exit failed", slog.String("model", c.name), slog.String("error", err.Error()))
		return
	}
	if st != nil {
		c.exits.note(container, *st)
	}
}

// reportExits replaces a progress status with the crash it would otherwise hide.
func (c *Controller) reportExits(container string, res reconcile.Result) reconcile.Result {
	if c.exits == nil || len(res.Conditions) == 0 {
		return res
	}
	if res.Conditions[0].Status == reconcile.ConditionTrue {
		c.exits.clear(container)
		return res
	}
	x, bad := c.exits.failing(container)
	if !bad {
		return res
	}
	return notReady(reasonEngineCrashing, fmt.Sprintf("the engine keeps exiting (%d times, last: %s) and is being restarted; check the model logs", x.count, x.cause))
}
