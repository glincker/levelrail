package api

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"sync"

	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

// TemplateUpgradeRunStore keeps upgrade runs across control plane restarts.
type TemplateUpgradeRunStore interface {
	StartTemplateUpgradeRun(ctx context.Context, r store.TemplateUpgradeRun, keep int) (int64, error)
	UpdateTemplateUpgradeRun(ctx context.Context, r store.TemplateUpgradeRun) error
	LatestTemplateUpgradeRun(ctx context.Context, appID string) (store.TemplateUpgradeRun, error)
	LatestTemplateUpgradeRuns(ctx context.Context) ([]store.TemplateUpgradeRun, error)
}

// templateUpgradeRun is the progress of one apply, readable while it runs.
type templateUpgradeRun struct {
	AppID            string `json:"app_id"`
	State            string `json:"state"`
	Message          string `json:"message,omitempty"`
	FromRevision     int    `json:"from_revision"`
	ToRevision       int    `json:"to_revision"`
	RollbackRevision int    `json:"rollback_revision,omitempty"`
	StartedAt        string `json:"started_at"`
	FinishedAt       string `json:"finished_at,omitempty"`
	rowID            int64
}

func (r templateUpgradeRun) row() store.TemplateUpgradeRun {
	// ref: 1555308c6027
	return store.TemplateUpgradeRun{
		ID: r.rowID, AppID: r.AppID, State: r.State, Message: r.Message, FromRevision: r.FromRevision,
		ToRevision: r.ToRevision, RollbackRevision: r.RollbackRevision, StartedAt: r.StartedAt, FinishedAt: r.FinishedAt,
	}
}

func templateUpgradeRunView(r store.TemplateUpgradeRun) templateUpgradeRun {
	return templateUpgradeRun{
		AppID: r.AppID, State: r.State, Message: r.Message, FromRevision: r.FromRevision,
		ToRevision: r.ToRevision, RollbackRevision: r.RollbackRevision, StartedAt: r.StartedAt, FinishedAt: r.FinishedAt, rowID: r.ID,
	}
}

// templateUpgradeRuns guards one run per app in this process and writes each change through to
// the store. A nil db keeps runs in memory only.
type templateUpgradeRuns struct {
	mu     sync.Mutex
	runs   map[string]*templateUpgradeRun
	db     TemplateUpgradeRunStore
	keep   func(context.Context) int
	logger *slog.Logger
}

// bind makes runs durable when the store keeps them; settings are read per run.
func (t *templateUpgradeRuns) bind(rt *Router, s Store) {
	t.db, _ = s.(TemplateUpgradeRunStore)
	t.logger = rt.logger
	t.keep = func(ctx context.Context) int { return rt.bulkLimit(ctx, runtimesettings.KeyTemplateUpgradeRunHistory) }
}

func (t *templateUpgradeRuns) start(ctx context.Context, run templateUpgradeRun) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	if cur := t.runs[run.AppID]; cur != nil && cur.State == upgradeStateWatching {
		return false
	}
	if t.runs == nil {
		t.runs = map[string]*templateUpgradeRun{}
	}
	if t.db != nil {
		keep := 1
		if t.keep != nil {
			keep = t.keep(ctx)
		}
		id, err := t.db.StartTemplateUpgradeRun(context.WithoutCancel(ctx), run.row(), keep)
		if err != nil {
			t.warn("api: template upgrade run not saved", run.AppID, err)
		}
		run.rowID = id
	}
	t.runs[run.AppID] = &run
	return true
}

func (t *templateUpgradeRuns) update(app string, fn func(*templateUpgradeRun)) {
	t.mu.Lock()
	defer t.mu.Unlock()
	cur := t.runs[app]
	if cur == nil {
		return
	}
	fn(cur)
	if t.db == nil || cur.rowID == 0 {
		return
	}
	// The request that started the run is long gone when the watcher finishes it.
	if err := t.db.UpdateTemplateUpgradeRun(context.Background(), cur.row()); err != nil {
		t.warn("api: template upgrade run update not saved", app, err)
	}
}

func (t *templateUpgradeRuns) warn(msg, app string, err error) {
	if t.logger != nil {
		t.logger.Warn(msg, slog.String("app", app), slog.String("error", err.Error()))
	}
}

// get returns the run held by this process.
func (t *templateUpgradeRuns) get(app string) (templateUpgradeRun, bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if cur := t.runs[app]; cur != nil {
		return *cur, true
	}
	return templateUpgradeRun{}, false
}

// latest returns the app's newest run, including ones from before a restart.
func (t *templateUpgradeRuns) latest(ctx context.Context, app string) (templateUpgradeRun, bool, error) {
	mem, ok := t.get(app)
	if t.db == nil || (ok && mem.rowID == 0) {
		return mem, ok, nil
	}
	row, err := t.db.LatestTemplateUpgradeRun(ctx, app)
	if errors.Is(err, store.ErrTemplateUpgradeRunNotFound) {
		return templateUpgradeRun{}, false, nil
	}
	if err != nil {
		return templateUpgradeRun{}, false, err
	}
	return templateUpgradeRunView(row), true, nil
}

// handleGetTemplateUpgradeRun handles GET /api/v1/apps/{name}/template-upgrade/run.
func (rt *Router) handleGetTemplateUpgradeRun(w http.ResponseWriter, r *http.Request) {
	appID := r.PathValue("name")
	run, ok, err := rt.templateUpgrades.latest(r.Context(), appID)
	if err != nil {
		rt.internalError(w, "api: template upgrade: read run failed", err, slog.String("app", appID))
		return
	}
	if !ok {
		writeError(w, http.StatusNotFound, "no template upgrade has run for this app")
		return
	}
	writeJSON(w, http.StatusOK, run)
}

// recentTemplateUpgradeRuns lists the newest run of each app the predicate allows.
func (rt *Router) recentTemplateUpgradeRuns(ctx context.Context, allowed func(resourceRef) (bool, error)) ([]templateUpgradeRun, error) {
	out := []templateUpgradeRun{}
	if rt.templateUpgrades.db == nil {
		return out, nil
	}
	rows, err := rt.templateUpgrades.db.LatestTemplateUpgradeRuns(ctx)
	if err != nil {
		return nil, err
	}
	for _, row := range rows {
		ok, err := allowed(appRef(row.AppID))
		if err != nil {
			return nil, err
		}
		if ok {
			out = append(out, templateUpgradeRunView(row))
		}
	}
	return out, nil
}
