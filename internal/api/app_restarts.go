package api

import (
	"context"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

type restartEventLister interface {
	ListRestartEvents(ctx context.Context, name string, limit int) ([]store.RestartEvent, error)
}

type appRestartResource struct {
	At        time.Time `json:"at"`
	Container string    `json:"container"`
	ExitCode  *int      `json:"exit_code,omitempty"`
	OOMKilled bool      `json:"oom_killed"`
}

type appRestartsResource struct {
	Restarts []appRestartResource `json:"restarts"`
}

// handleListAppRestarts lists when the app's container restarted, its exit code and whether it ran out of memory.
func (rt *Router) handleListAppRestarts(w http.ResponseWriter, r *http.Request) {
	// ref: fc297bfac540
	name := r.PathValue("name")
	lister, ok := rt.apps.(restartEventLister)
	if !ok {
		writeError(w, http.StatusNotImplemented, "restart history is not available")
		return
	}
	limit := rt.RuntimeSettings().Int(r.Context(), runtimesettings.KeyRestartHistoryKeep)
	if raw := r.URL.Query().Get("limit"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n <= 0 {
			writeError(w, http.StatusBadRequest, "limit must be a positive number")
			return
		}
		limit = min(n, limit)
	}
	events, err := lister.ListRestartEvents(r.Context(), name, limit)
	if err != nil {
		rt.internalError(w, "api: list app restarts", err, slog.String("name", name))
		return
	}
	out := appRestartsResource{Restarts: make([]appRestartResource, 0, len(events))}
	for _, e := range events {
		out.Restarts = append(out.Restarts, appRestartResource{At: e.At.UTC(), Container: e.Container, ExitCode: e.ExitCode, OOMKilled: e.OOMKilled})
	}
	writeJSON(w, http.StatusOK, out)
}
