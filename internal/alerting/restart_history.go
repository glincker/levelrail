package alerting

import (
	"context"
	"log/slog"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

// RestartHistory persists one restart for the per app history view.
type RestartHistory interface {
	RecordRestartEvent(ctx context.Context, e store.RestartEvent) error
}

type containerExit struct {
	at   time.Time
	code *int
	oom  bool
}

// crashed excludes clean exits and the codes an ordinary docker stop leaves (SIGKILL, SIGTERM).
func (e containerExit) crashed() bool {
	// ref: 98123fb5719f
	return e.oom || (e.code != nil && *e.code != 0 && *e.code != 137 && *e.code != 143)
}

// WithHistory records every restart with how the container stopped before it.
func (t *RestartTracker) WithHistory(h RestartHistory, logger *slog.Logger) *RestartTracker {
	if logger == nil {
		logger = slog.Default()
	}
	t.history = h
	t.logger = logger
	return t
}

func (t *RestartTracker) noteOOM(containerName string, at time.Time) {
	t.mu.Lock()
	defer t.mu.Unlock()
	e := t.exits[containerName]
	e.at, e.oom = at, true
	t.exits[containerName] = e
}

func (t *RestartTracker) noteExit(containerName string, at time.Time, code int, hasCode bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	e := t.exits[containerName]
	e.at = at
	if hasCode {
		e.code = &code
	}
	t.exits[containerName] = e
}

func (t *RestartTracker) recordHistory(h RestartHistory, resourceID, containerName string, at time.Time, exit containerExit) {
	name, ok := strings.CutPrefix(resourceID, "service:")
	if h == nil || !ok || name == "" {
		return
	}
	err := h.RecordRestartEvent(context.Background(), store.RestartEvent{ServiceName: name, Container: containerName, At: at, ExitCode: exit.code, OOMKilled: exit.oom})
	if err != nil {
		t.logger.Error("alerting: record restart history failed", slog.String("error", err.Error()), slog.String("resource_id", resourceID))
	}
}
