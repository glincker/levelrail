package api

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/datamigrate"
	"github.com/glincker/levelrail/internal/safego"
	"github.com/glincker/levelrail/internal/store"
)

const (
	sqliteMoveRehearsing = "rehearsing"
	sqliteMoveRehearsed  = "rehearsed"
	sqliteMoveSwitching  = "switching"
	sqliteMoveSwitched   = "switched"
	sqliteMoveFailed     = "failed"
	sqliteMoveUndone     = "undone"

	sqliteMoveDefaultEnv = "DATABASE_URL"
	// A move that has not reported for this long was cut off by a restart.
	sqliteMoveStale    = 4 * time.Hour
	sqliteMoveStopWait = 5 * time.Minute
	sqliteMoveStopPoll = 2 * time.Second
)

// SqliteMoveStore persists the state of SQLite to Postgres moves.
type SqliteMoveStore interface {
	SaveAppSqliteMove(ctx context.Context, m store.AppSqliteMove) error
	GetAppSqliteMove(ctx context.Context, app string) (*store.AppSqliteMove, error)
}

type sqliteMoveRequest struct {
	Volume   string `json:"volume"`
	Path     string `json:"path"`
	Database string `json:"database,omitempty"`
	EnvVar   string `json:"env_var,omitempty"`
	Confirm  string `json:"confirm,omitempty"`
	// StopApp stops a running app for the copy and starts it again afterwards.
	StopApp bool `json:"stop_app,omitempty"`
}

// sqliteMoveHooks run around the background copy; finally runs whatever the outcome.
type sqliteMoveHooks struct {
	before, after func(context.Context) error
	finally       func(context.Context)
}

type sqliteMoveResource struct {
	Volume    string `json:"volume,omitempty"`
	Path      string `json:"path,omitempty"`
	Database  string `json:"database,omitempty"`
	EnvVar    string `json:"env_var,omitempty"`
	Phase     string `json:"phase"`
	Detail    string `json:"detail,omitempty"`
	UpdatedAt string `json:"updated_at,omitempty"`
}

func toSqliteMoveResource(m store.AppSqliteMove) sqliteMoveResource {
	// ref: c85b5d903f56
	return sqliteMoveResource{Volume: m.Volume, Path: m.Path, Database: m.Database, EnvVar: m.EnvVar, Phase: m.Phase, Detail: m.Detail, UpdatedAt: m.UpdatedAt}
}

func sqliteMoveBusy(m *store.AppSqliteMove, now time.Time) bool {
	if m == nil || (m.Phase != sqliteMoveRehearsing && m.Phase != sqliteMoveSwitching) {
		return false
	}
	at, err := time.Parse(time.RFC3339, m.UpdatedAt)
	return err != nil || now.Sub(at) < sqliteMoveStale
}

func (rt *Router) sqliteMoveStore(w http.ResponseWriter) (SqliteMoveStore, bool) {
	st, ok := rt.databases.(SqliteMoveStore)
	if !ok || rt.execRuntime == nil {
		writeError(w, http.StatusNotImplemented, "exec is not configured on this control plane")
		return nil, false
	}
	return st, true
}

func (rt *Router) sqliteMoveOf(ctx context.Context, st SqliteMoveStore, app string) (*store.AppSqliteMove, error) {
	m, err := st.GetAppSqliteMove(ctx, app)
	if errors.Is(err, store.ErrSqliteMoveNotFound) {
		return nil, nil
	}
	return m, err
}

// sqliteMoveVolume resolves the app's volume and the runtime of its node.
func (rt *Router) sqliteMoveVolume(w http.ResponseWriter, r *http.Request, app, volume string) (string, *store.DesiredService, bool) {
	name, ok := rt.loadServiceVolume(w, r, app, volume, "api: sqlite move: load volume failed")
	if !ok {
		return "", nil, false
	}
	svc, err := rt.apps.GetDesiredService(r.Context(), app)
	if err != nil {
		rt.internalError(w, "api: sqlite move: load app failed", err, slog.String("name", app))
		return "", nil, false
	}
	return name, svc, true
}

// handleGetSqliteMove returns the state of a SQLite to Postgres move.
// handleGetSqliteMove handles GET /api/v1/apps/{name}/sqlite-move.
func (rt *Router) handleGetSqliteMove(w http.ResponseWriter, r *http.Request) {
	st, ok := rt.sqliteMoveStore(w)
	if !ok {
		return
	}
	m, err := rt.sqliteMoveOf(r.Context(), st, r.PathValue("name"))
	if err != nil {
		rt.internalError(w, "api: get sqlite move failed", err)
		return
	}
	if m == nil {
		writeJSON(w, http.StatusOK, sqliteMoveResource{Phase: "none"})
		return
	}
	writeJSON(w, http.StatusOK, toSqliteMoveResource(*m))
}

// handleListSqliteFiles lists SQLite files found in a volume.
// handleListSqliteFiles handles GET /api/v1/apps/{name}/sqlite-move/files?volume=.
func (rt *Router) handleListSqliteFiles(w http.ResponseWriter, r *http.Request) {
	if _, ok := rt.sqliteMoveStore(w); !ok {
		return
	}
	app := r.PathValue("name")
	volume, svc, ok := rt.sqliteMoveVolume(w, r, app, r.URL.Query().Get("volume"))
	if !ok {
		return
	}
	runtime, err := rt.execRuntime(svc.NodeID)
	if err != nil {
		rt.internalError(w, "api: sqlite move: resolve runtime failed", err)
		return
	}
	files, err := datamigrate.ListSqliteFiles(r.Context(), runtime, volume)
	if err != nil {
		rt.internalError(w, "api: list sqlite files failed", err, slog.String("name", app))
		return
	}
	writeJSON(w, http.StatusOK, map[string][]string{"files": files})
}

// handlePlanSqliteMove previews a SQLite to Postgres move.
// handlePlanSqliteMove handles POST /api/v1/apps/{name}/sqlite-move/plan. Nothing is written.
func (rt *Router) handlePlanSqliteMove(w http.ResponseWriter, r *http.Request) {
	if _, ok := rt.sqliteMoveStore(w); !ok {
		return
	}
	var req sqliteMoveRequest
	if !decodeReq(w, r, &req) {
		return
	}
	// A plan may name the target it is for; naming one needs the same access as loading into it.
	if !rt.authorizeRefs(w, r, AbilityWrite, sqliteTargetDenial, databaseRef(req.Database)) || !rt.authorizeAgentRefs(w, r, databaseRef(req.Database)) {
		return
	}
	app := r.PathValue("name")
	volume, svc, ok := rt.sqliteMoveVolume(w, r, app, req.Volume)
	if !ok {
		return
	}
	if err := datamigrate.ValidateSqliteFile(req.Path); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	runtime, err := rt.execRuntime(svc.NodeID)
	if err != nil {
		rt.internalError(w, "api: sqlite move: resolve runtime failed", err)
		return
	}
	src, err := datamigrate.OpenSqlite(r.Context(), runtime, volume, req.Path)
	if err != nil {
		writeError(w, http.StatusBadRequest, "could not read the file as a SQLite database")
		return
	}
	defer src.Close()
	plan, err := src.Plan(r.Context())
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, plan)
}

var sqliteTargetDenial = refDenial{http.StatusForbidden, "writing into that database needs write access to it"}

// sqliteMoveTarget checks the Postgres database the caller wants to load into.
func (rt *Router) sqliteMoveTarget(w http.ResponseWriter, r *http.Request, name string) (*store.DesiredDatabase, bool) {
	if name == "" {
		writeError(w, http.StatusBadRequest, "database is required")
		return nil, false
	}
	if !rt.authorizeRefs(w, r, AbilityWrite, sqliteTargetDenial, databaseRef(name)) || !rt.authorizeAgentRefs(w, r, databaseRef(name)) {
		return nil, false
	}
	d, err := rt.databases.GetDesiredDatabase(r.Context(), name)
	if errors.Is(err, store.ErrDatabaseNotFound) {
		writeError(w, http.StatusBadRequest, "unknown database")
		return nil, false
	}
	if err != nil {
		rt.internalError(w, "api: sqlite move: load database failed", err, slog.String("name", name))
		return nil, false
	}
	if d.Engine != store.EnginePostgres {
		writeError(w, http.StatusBadRequest, "the target must be a managed PostgreSQL database")
		return nil, false
	}
	return d, true
}

// sqliteLoad copies the file into the target and records the tables it made.
func (rt *Router) sqliteLoad(ctx context.Context, m *store.AppSqliteMove, volume, nodeID string, d *store.DesiredDatabase) (string, error) {
	source, err := rt.execRuntime(nodeID)
	if err != nil {
		return "", err
	}
	target, err := rt.execRuntime(d.NodeID)
	if err != nil {
		return "", err
	}
	state, err := target.InspectByName(ctx, databaseContainerName(d.Name))
	if err != nil {
		return "", fmt.Errorf("inspect database %q: %w", d.Name, err)
	}
	if state == nil || !state.Running {
		return "", fmt.Errorf("database %q is not running", d.Name)
	}
	src, err := datamigrate.OpenSqlite(ctx, source, volume, m.Path)
	if err != nil {
		return "", err
	}
	defer src.Close()
	plan, err := src.Plan(ctx)
	if err != nil {
		return "", err
	}
	v, err := src.Load(ctx, plan, m.Tables, target, state.ID)
	if err != nil {
		return "", err
	}
	m.Tables = m.Tables[:0]
	rows := int64(0)
	var wrong []string
	for _, t := range v.Tables {
		m.Tables = append(m.Tables, t.Name)
		rows += t.Target
		if !t.OK {
			wrong = append(wrong, fmt.Sprintf("%s (%d of %d)", t.Name, t.Target, t.Source))
		}
	}
	if v.Mismatched > 0 {
		return "", fmt.Errorf("row counts differ: %s", strings.Join(wrong, ", "))
	}
	return fmt.Sprintf("%d tables, %d rows, row counts match", v.Checked, rows), nil
}

// handleRehearseSqliteMove loads a copy of the SQLite data into an empty database.
// handleRehearseSqliteMove handles POST /api/v1/apps/{name}/sqlite-move/rehearse.
// It loads a copy into an empty database; the app keeps using its file.
func (rt *Router) handleRehearseSqliteMove(w http.ResponseWriter, r *http.Request) {
	st, ok := rt.sqliteMoveStore(w)
	if !ok {
		return
	}
	var req sqliteMoveRequest
	if !decodeReq(w, r, &req) {
		return
	}
	app := r.PathValue("name")
	volume, svc, ok := rt.sqliteMoveVolume(w, r, app, req.Volume)
	if !ok {
		return
	}
	if err := datamigrate.ValidateSqliteFile(req.Path); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	d, ok := rt.sqliteMoveTarget(w, r, req.Database)
	if !ok {
		return
	}
	defer lockAppName(app)()
	m, err := rt.sqliteMoveOf(r.Context(), st, app)
	if err != nil {
		rt.internalError(w, "api: sqlite rehearsal: load state failed", err)
		return
	}
	if sqliteMoveBusy(m, time.Now()) {
		writeError(w, http.StatusConflict, "a move of this app is already running")
		return
	}
	if m != nil && m.Phase == sqliteMoveSwitched {
		writeError(w, http.StatusConflict, "this app already uses Postgres: undo the switch first")
		return
	}
	if sqliteTargetInUse(svc, d.Name) {
		writeError(w, http.StatusConflict, "this app reads from that database, a rehearsal would replace its rows")
		return
	}
	next := store.AppSqliteMove{App: app, Volume: req.Volume, Path: req.Path, Database: d.Name, Phase: sqliteMoveRehearsing}
	// Tables made by an earlier rehearsal into the same database are ours to replace, but after an undo
	// they hold the rows the app wrote while it was switched.
	if m != nil && m.Database == d.Name && m.Phase != sqliteMoveUndone {
		next.Tables = m.Tables
	}
	rt.runSqliteMove(w, r, st, next, volume, svc.NodeID, d, sqliteMoveRehearsed, sqliteMoveHooks{})
}

func sqliteTargetInUse(svc *store.DesiredService, database string) bool {
	for _, ref := range svc.DatabaseEnv {
		if ref.Database == database {
			return true
		}
	}
	return false
}

// sqliteSwitchRefusal says why the app may not change databases now, or "". It holds the switch to what a deploy
// must pass, and to a stopped app: rows written during the copy would be lost. Unknown refuses.
func (rt *Router) sqliteSwitchRefusal(ctx context.Context, app, envVar string, link store.DatabaseEnvRef, willStop bool) string {
	if msg := rt.sqliteEnvRefusal(ctx, app, envVar, &link); msg != "" || willStop {
		return msg
	}
	svc, err := rt.apps.GetDesiredService(ctx, app)
	if err != nil {
		return "the app could not be read, try again"
	}
	if !svc.Suspended {
		return "stop the app first: rows it writes during the copy would be lost"
	}
	containers, err := rt.listProcessContainers(ctx, svc)
	if err != nil {
		return "it could not be checked that the app is stopped, try again"
	}
	if slices.ContainsFunc(containers, func(c processContainer) bool { return c.Running }) {
		return "the app is still stopping, try again in a moment"
	}
	return ""
}

// sqliteEnvRefusal holds a change of the app's database variable to what a deploy must pass. A nil link removes it.
func (rt *Router) sqliteEnvRefusal(ctx context.Context, app, envVar string, link *store.DatabaseEnvRef) string {
	svc, err := rt.apps.GetDesiredService(ctx, app)
	if err != nil {
		return "the app could not be read, try again"
	}
	if err := rt.appLockError(ctx, app); err != nil {
		return err.Error()
	}
	frozen, reason, err := rt.freezeCheck(ctx, app)
	if err != nil {
		return "the deploy freeze could not be checked, try again"
	}
	if frozen {
		return "deploy freeze: " + reason
	}
	if _, protected, err := rt.scheduledDeployEnvironment(ctx, *svc); err != nil {
		return "the environment's approval rule could not be checked, try again"
	} else if protected {
		return "changes in this environment need an approval, which a database switch cannot ask for"
	}
	after := *svc
	after.DatabaseEnv = maps.Clone(svc.DatabaseEnv)
	if after.DatabaseEnv == nil {
		after.DatabaseEnv = map[string]store.DatabaseEnvRef{}
	}
	if link == nil {
		delete(after.DatabaseEnv, envVar)
	} else {
		after.DatabaseEnv[envVar] = *link
	}
	if err := rt.envContractBuildRefusal(ctx, &after, "sqlite move"); err != nil {
		return err.Error()
	}
	return ""
}

// handleSwitchSqliteMove moves the app from SQLite to Postgres.
// handleSwitchSqliteMove handles POST /api/v1/apps/{name}/sqlite-move/switch:
// copies once more, then points the app's variable at Postgres.
func (rt *Router) handleSwitchSqliteMove(w http.ResponseWriter, r *http.Request) {
	st, ok := rt.sqliteMoveStore(w)
	if !ok {
		return
	}
	var req sqliteMoveRequest
	if !decodeReq(w, r, &req) {
		return
	}
	app := r.PathValue("name")
	if req.Confirm != app {
		writeError(w, http.StatusBadRequest, "confirm must repeat the app name")
		return
	}
	if req.EnvVar == "" {
		req.EnvVar = sqliteMoveDefaultEnv
	}
	defer lockAppName(app)()
	if rt.refuseIfProtected(w, r, app) || rt.refuseModelOwned(w, r, app, req.EnvVar) {
		return
	}
	m, err := rt.sqliteMoveOf(r.Context(), st, app)
	if err != nil {
		rt.internalError(w, "api: sqlite switch: load state failed", err)
		return
	}
	if m == nil || sqliteMoveBusy(m, time.Now()) || m.Phase != sqliteMoveRehearsed {
		writeError(w, http.StatusConflict, "run a successful rehearsal first")
		return
	}
	volume, svc, ok := rt.sqliteMoveVolume(w, r, app, m.Volume)
	if !ok {
		return
	}
	d, ok := rt.sqliteMoveTarget(w, r, m.Database)
	if !ok {
		return
	}
	link := store.DatabaseEnvRef{Database: d.Name, Field: defaultConnectionFieldRequest}
	stop := req.StopApp && !svc.Suspended
	if msg := rt.sqliteSwitchRefusal(r.Context(), app, req.EnvVar, link, stop); msg != "" {
		writeError(w, http.StatusConflict, msg)
		return
	}
	next := *m
	next.Phase, next.Detail, next.EnvVar = sqliteMoveSwitching, "", req.EnvVar
	next.PrevDatabase, next.PrevField = "", ""
	if ref, linked := svc.DatabaseEnv[req.EnvVar]; linked {
		next.PrevDatabase, next.PrevField = ref.Database, ref.Field
	}
	hooks := sqliteMoveHooks{after: func(ctx context.Context) error {
		defer lockAppName(app)()
		if msg := rt.sqliteSwitchRefusal(ctx, app, req.EnvVar, link, false); msg != "" {
			return errors.New(msg)
		}
		if err := rt.apps.SetServiceDatabaseEnvVar(ctx, app, req.EnvVar, &link); err != nil {
			return fmt.Errorf("point %s at the database: %w", req.EnvVar, err)
		}
		rt.nudgeReconciler()
		return nil
	}}
	if stop {
		if err := rt.apps.UpdateServiceSuspended(r.Context(), app, true); err != nil {
			rt.internalError(w, "api: sqlite switch: stop app failed", err, slog.String("name", app))
			return
		}
		rt.nudgeReconciler()
		hooks.before = func(ctx context.Context) error { return rt.waitSqliteAppStopped(ctx, app) }
		hooks.finally = func(ctx context.Context) {
			if err := rt.apps.UpdateServiceSuspended(ctx, app, false); err != nil {
				rt.logger.Error("api: sqlite switch: start app again failed", slog.String("app", app), slog.String("error", err.Error()))
				return
			}
			rt.nudgeReconciler()
		}
	}
	if !rt.runSqliteMove(w, r, st, next, volume, svc.NodeID, d, sqliteMoveSwitched, hooks) {
		return
	}
	rt.recordAppEvent(r, store.AppEvent{
		AppName: app, Kind: store.AppEventEnvChange, Keys: []string{req.EnvVar},
		Title: "Moving from SQLite to Postgres", Detail: req.EnvVar + " will come from " + d.Name,
	})
}

// waitSqliteAppStopped returns once no container of the app runs, so no write is lost.
func (rt *Router) waitSqliteAppStopped(ctx context.Context, app string) error {
	ctx, cancel := context.WithTimeout(ctx, sqliteMoveStopWait)
	defer cancel()
	tick := time.NewTicker(sqliteMoveStopPoll)
	defer tick.Stop()
	for {
		svc, err := rt.apps.GetDesiredService(ctx, app)
		if err != nil {
			return fmt.Errorf("read the app: %w", err)
		}
		containers, err := rt.listProcessContainers(ctx, svc)
		if err == nil && !slices.ContainsFunc(containers, func(c processContainer) bool { return c.Running }) {
			return nil
		}
		select {
		case <-ctx.Done():
			return errors.New("the app did not stop in time, nothing was switched")
		case <-tick.C:
		}
	}
}

// runSqliteMove records the running phase, answers, and does the copy in the background.
func (rt *Router) runSqliteMove(w http.ResponseWriter, r *http.Request, st SqliteMoveStore, m store.AppSqliteMove,
	volume, nodeID string, d *store.DesiredDatabase, done string, hooks sqliteMoveHooks) bool {
	if err := st.SaveAppSqliteMove(r.Context(), m); err != nil {
		if hooks.finally != nil {
			hooks.finally(context.WithoutCancel(r.Context()))
		}
		rt.internalError(w, "api: sqlite move: save state failed", err)
		return false
	}
	res := toSqliteMoveResource(m)
	go func() { //nolint:gosec // the copy must outlive this request
		finallyRan := false
		defer safego.RecoverThen("sqlite move", func() {
			m.Phase, m.Detail = sqliteMoveFailed, panicRunMessage
			rt.logPanicRowError(m.App, st.SaveAppSqliteMove(context.Background(), m))
			if !finallyRan && hooks.finally != nil {
				hooks.finally(context.Background())
			}
		})
		ctx, cancel := context.WithTimeout(context.Background(), sqliteMoveStale)
		defer cancel()
		var detail string
		var err error
		if hooks.before != nil {
			err = hooks.before(ctx)
		}
		if err == nil {
			detail, err = rt.sqliteLoad(ctx, &m, volume, nodeID, d)
		}
		if err == nil && hooks.after != nil {
			err = hooks.after(ctx)
		}
		if hooks.finally != nil {
			finallyRan = true
			hooks.finally(context.WithoutCancel(ctx))
		}
		m.Phase, m.Detail = done, detail
		if err != nil {
			m.Phase, m.Detail = sqliteMoveFailed, err.Error()
			rt.logger.Error("api: sqlite move failed", slog.String("app", m.App), slog.String("error", err.Error()))
		}
		if err := st.SaveAppSqliteMove(context.WithoutCancel(ctx), m); err != nil {
			rt.logger.Error("api: sqlite move: save result failed", slog.String("app", m.App), slog.String("error", err.Error()))
		}
	}()
	writeJSON(w, http.StatusAccepted, res)
	return true
}

// handleUndoSqliteMove points the app back at its SQLite file.
// handleUndoSqliteMove handles POST /api/v1/apps/{name}/sqlite-move/undo. The
// file was never changed; rows written to Postgres since the switch stay there.
func (rt *Router) handleUndoSqliteMove(w http.ResponseWriter, r *http.Request) {
	st, ok := rt.sqliteMoveStore(w)
	if !ok {
		return
	}
	var req sqliteMoveRequest
	if !decodeReq(w, r, &req) {
		return
	}
	app := r.PathValue("name")
	if req.Confirm != app {
		writeError(w, http.StatusBadRequest, "confirm must repeat the app name")
		return
	}
	defer lockAppName(app)()
	if rt.refuseIfProtected(w, r, app) {
		return
	}
	m, err := rt.sqliteMoveOf(r.Context(), st, app)
	if err != nil {
		rt.internalError(w, "api: sqlite undo: load state failed", err)
		return
	}
	if m == nil || m.Phase != sqliteMoveSwitched {
		writeError(w, http.StatusConflict, "there is no switch to undo")
		return
	}
	var prev *store.DatabaseEnvRef
	if m.PrevDatabase != "" {
		prev = &store.DatabaseEnvRef{Database: m.PrevDatabase, Field: m.PrevField}
	}
	if msg := rt.sqliteEnvRefusal(r.Context(), app, m.EnvVar, prev); msg != "" {
		writeError(w, http.StatusConflict, msg)
		return
	}
	if err := rt.apps.SetServiceDatabaseEnvVar(r.Context(), app, m.EnvVar, prev); err != nil {
		rt.internalError(w, "api: sqlite undo failed", err, slog.String("name", app))
		return
	}
	m.Phase, m.Detail = sqliteMoveUndone, "the app reads its SQLite file again"
	if err := st.SaveAppSqliteMove(r.Context(), *m); err != nil {
		rt.internalError(w, "api: sqlite undo: save state failed", err)
		return
	}
	rt.recordAppEvent(r, store.AppEvent{
		AppName: app, Kind: store.AppEventEnvChange, Keys: []string{m.EnvVar},
		Title: "Returned to SQLite", Detail: m.EnvVar + " is back to its earlier value",
	})
	rt.nudgeReconciler()
	writeJSON(w, http.StatusOK, toSqliteMoveResource(*m))
}
