package api

import (
	"context"
	"errors"
	"log/slog"
	"maps"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/dbauthz"
	"github.com/glincker/levelrail/internal/dbsessions"
	"github.com/glincker/levelrail/internal/dbviewer"
	"github.com/glincker/levelrail/internal/store"
)

type sessionAppCount struct {
	App         string `json:"app"`
	Connections int    `json:"connections"`
}

type databaseSessionsResponse struct {
	Database string `json:"database"`
	Engine   string `json:"engine"`
	External bool   `json:"external"`
	dbsessions.Snapshot
	Tree  []dbsessions.Node `json:"tree"`
	ByApp []sessionAppCount `json:"by_app"`
	// MayAct says whether this caller holds the right to cancel or end sessions.
	MayAct        bool   `json:"may_act"`
	PoolerEnabled bool   `json:"pooler_enabled"`
	PollSeconds   int    `json:"poll_seconds"`
	CheckedAt     string `json:"checked_at"`
}

type sessionTimeout struct {
	Name      string `json:"name"`
	Current   string `json:"current"`
	Suggested string `json:"suggested"`
	// Optional marks a timeout that is only set when asked for; Note says what it does to normal work.
	Optional bool   `json:"optional,omitempty"`
	Note     string `json:"note,omitempty"`
}

type databaseSessionsDiagnosisResponse struct {
	Database  string               `json:"database"`
	Engine    string               `json:"engine"`
	Diagnosis dbsessions.Diagnosis `json:"diagnosis"`
	// Timeouts are the guard settings with their current value, empty for a database Levelrail does not run.
	Timeouts        []sessionTimeout `json:"timeouts"`
	OtherStaged     bool             `json:"other_changes_staged"`
	PoolerSuggested bool             `json:"pooler_suggested"`
	MayAct          bool             `json:"may_act"`
}

type sessionTimeoutsRequest struct {
	// Set maps a timeout to its new value; an empty value returns it to the engine default.
	Set map[string]string `json:"set"`
	// Expected holds the value shown to the person who confirmed.
	Expected map[string]string `json:"expected"`
	Confirm  bool              `json:"confirm"`
	DryRun   bool              `json:"dry_run"`
}

type sessionTimeoutChange struct {
	Name string `json:"name"`
	Old  string `json:"old"`
	New  string `json:"new"`
}

type sessionTimeoutsResponse struct {
	Database string                 `json:"database"`
	Changes  []sessionTimeoutChange `json:"changes"`
	Applied  bool                   `json:"applied"`
}

type sessionsContext struct {
	target  dbviewer.Target
	desired *store.DesiredDatabase
	opts    dbsessions.Options
}

// databaseSessionsTarget resolves the database and refuses engines without a session view, rather than showing an empty list.
func (rt *Router) databaseSessionsTarget(w http.ResponseWriter, r *http.Request) (sessionsContext, bool) {
	// ref: 7817fd0daacd
	name := r.PathValue("name")
	if d, err := rt.databases.GetDesiredDatabase(r.Context(), name); err == nil {
		switch d.Engine {
		case store.EnginePostgres, store.EngineMySQL, store.EngineMariaDB:
		default:
			writeError(w, http.StatusBadRequest, dbsessions.ErrUnsupported.Error()+", not "+d.Engine)
			return sessionsContext{}, false
		}
	}
	target, desired, ok := rt.viewerTarget(w, r, false)
	if !ok {
		return sessionsContext{}, false
	}
	if !dbsessions.Supported(target.Dialect) {
		writeError(w, http.StatusBadRequest, dbsessions.ErrUnsupported.Error())
		return sessionsContext{}, false
	}
	cfg := rt.runtimeSettings.DBSessions(r.Context())
	return sessionsContext{target: target, desired: desired, opts: dbsessions.Options{
		Timeout: cfg.Timeout, MaxSessions: cfg.MaxSessions, StatementChars: cfg.StatementChars,
		AppIPs: rt.sessionAppIPs(r.Context(), target),
	}}, true
}

// sessionAppIPs maps container addresses to app names; without it sessions just show no app.
func (rt *Router) sessionAppIPs(ctx context.Context, t dbviewer.Target) map[string]string {
	lister, ok := t.Exec.(interface {
		AppContainerIPs(context.Context) (map[string]string, error)
	})
	if !ok || t.External {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, dockerInspectTimeout)
	defer cancel()
	ips, err := lister.AppContainerIPs(ctx)
	if err != nil {
		rt.logger.Debug("api: database sessions: app addresses unavailable", slog.String("error", err.Error()))
	}
	return ips
}

// readSessions reads at most once per configured interval per database.
func (rt *Router) readSessions(w http.ResponseWriter, r *http.Request, sc sessionsContext) (dbsessions.Snapshot, bool) {
	label := sc.desired.Name
	key := rt.advisorCacheKey(r, label, sc.target.ContainerID) + "|sessions"
	v, _, _, err := viewerOverviews.do(rt.runtimeSettings.DBSessions(r.Context()).MinInterval, label, key, func() (any, error) {
		snap, err := dbsessions.List(r.Context(), sc.target, sc.opts)
		if err != nil {
			rt.writeSessionError(w, r, label, err)
			return nil, errViewerLoadFailed
		}
		return snap, nil
	})
	if err != nil {
		if !errors.Is(err, errViewerLoadFailed) {
			rt.internalError(w, "api: database sessions failed", err, slog.String("name", label))
		}
		return dbsessions.Snapshot{}, false
	}
	snap, ok := v.(dbsessions.Snapshot)
	return snap, ok
}

const errCodeConnectionsExhausted = "connections_exhausted"

type connectionsExhaustedError struct {
	Error    string `json:"error"`
	Code     string `json:"code"`
	NextStep string `json:"next_step"`
	// Apps use this database; the ones this caller may not read are left out.
	Apps []string `json:"apps"`
}

// writeConnectionsExhausted says what frees a connection. An app list that cannot be read is left empty.
func (rt *Router) writeConnectionsExhausted(w http.ResponseWriter, r *http.Request, name string) {
	users, err := rt.appsUsingDatabase(r.Context(), name)
	if err != nil {
		rt.logger.Warn("api: list apps of a full database failed", slog.String("name", name), slog.String("error", err.Error()))
	}
	apps := rt.visibleApps(r, users)
	next := "Scale down or restart the app that holds the connections"
	if len(apps) > 0 {
		next += ". Apps that use this database: " + strings.Join(apps, ", ")
	}
	writeJSON(w, http.StatusServiceUnavailable, connectionsExhaustedError{
		Error: dbsessions.ErrConnectionsExhausted.Error() + ", so its sessions cannot be reached. " + next + ".",
		Code:  errCodeConnectionsExhausted, NextStep: next + ".", Apps: apps,
	})
}

func (rt *Router) writeSessionError(w http.ResponseWriter, r *http.Request, name string, err error) {
	var ee *dbsessions.EngineError
	switch {
	case errors.Is(err, dbsessions.ErrConnectionsExhausted):
		rt.writeConnectionsExhausted(w, r, name)
	case errors.Is(err, dbsessions.ErrStatementChanged):
		writeCodedError(w, http.StatusConflict, "statement_changed", dbsessions.ErrStatementChanged.Error())
	case errors.Is(err, dbsessions.ErrGone):
		writeCodedError(w, http.StatusConflict, "session_gone", dbsessions.ErrGone.Error())
	case errors.Is(err, dbsessions.ErrProtected):
		writeCodedError(w, http.StatusConflict, "session_protected", err.Error())
	case errors.Is(err, dbsessions.ErrRollingBack):
		writeCodedError(w, http.StatusConflict, "session_rolling_back", err.Error())
	case errors.Is(err, dbsessions.ErrNoGrant):
		writeCodedError(w, http.StatusForbidden, "session_no_grant", err.Error())
	case errors.As(err, &ee):
		writeError(w, http.StatusBadGateway, "the database refused: "+ee.Message)
	default:
		rt.writeViewerError(w, "api: database sessions failed", name, err)
	}
}

func (rt *Router) mayActOnSessions(r *http.Request) bool {
	return rt.stillAuthorizedForDatabase(r.Context(), r, dbauthz.ActionWrite, databaseResourceFromPath(r))
}

// handleListDatabaseSessions handles GET /api/v1/databases/{name}/sessions. Statement text is masked and cut.
func (rt *Router) handleListDatabaseSessions(w http.ResponseWriter, r *http.Request) {
	sc, ok := rt.databaseSessionsTarget(w, r)
	if !ok {
		return
	}
	snap, ok := rt.readSessions(w, r, sc)
	if !ok {
		return
	}
	writeJSON(w, http.StatusOK, databaseSessionsResponse{
		Database: sc.desired.Name, Engine: sc.desired.Engine, External: sc.target.External, Snapshot: snap,
		Tree: dbsessions.Tree(snap.Sessions), ByApp: sessionsByApp(snap.Sessions), MayAct: rt.mayActOnSessions(r),
		PoolerEnabled: sc.desired.PoolerEnabled, PollSeconds: rt.runtimeSettings.DBSessions(r.Context()).PollSeconds,
		CheckedAt: time.Now().UTC().Format(time.RFC3339),
	})
}

func sessionsByApp(sessions []dbsessions.Session) []sessionAppCount {
	counts := map[string]int{}
	for _, s := range sessions {
		if name := s.AppName(); name != "" {
			counts[name]++
		}
	}
	out := make([]sessionAppCount, 0, len(counts))
	for name, n := range counts {
		out = append(out, sessionAppCount{App: name, Connections: n})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Connections != out[j].Connections {
			return out[i].Connections > out[j].Connections
		}
		return out[i].App < out[j].App
	})
	return out
}

// handleDiagnoseDatabaseSessions handles GET /api/v1/databases/{name}/sessions/diagnosis.
func (rt *Router) handleDiagnoseDatabaseSessions(w http.ResponseWriter, r *http.Request) {
	sc, ok := rt.databaseSessionsTarget(w, r)
	if !ok {
		return
	}
	snap, ok := rt.readSessions(w, r, sc)
	if !ok {
		return
	}
	cfg := rt.runtimeSettings.DBSessions(r.Context())
	diag := dbsessions.Diagnose(snap, dbsessions.Thresholds{
		IdleTransaction:   time.Duration(rt.runtimeSettings.Advisor(r.Context()).IdleInTxMinutes) * time.Minute,
		ConnectionPercent: cfg.ConnectionPercent,
	})
	resp := databaseSessionsDiagnosisResponse{
		Database: sc.desired.Name, Engine: sc.desired.Engine, Diagnosis: diag, Timeouts: []sessionTimeout{},
		PoolerSuggested: diag.ConnectionsHigh && sc.desired.Engine == store.EnginePostgres && !sc.desired.PoolerEnabled && !sc.target.External,
		MayAct:          rt.mayActOnSessions(r),
	}
	if ps, ok := rt.databases.(databaseParamsStore); ok && !sc.target.External {
		p, err := ps.GetDatabaseEngineParams(r.Context(), sc.desired.Name)
		if err != nil {
			rt.internalError(w, "api: load database params failed", err, slog.String("name", sc.desired.Name))
			return
		}
		resp.OtherStaged = p.PendingRaw != nil
		for _, t := range rt.sessionTimeoutSuggestions(r.Context(), sc.desired.Engine) {
			t.Current = p.Applied[t.Name]
			resp.Timeouts = append(resp.Timeouts, t)
		}
	}
	writeJSON(w, http.StatusOK, resp)
}

// sessionTimeoutSuggestions lists the engine settings that keep a forgotten session or a lock queue from
// piling up. statement_timeout is optional: it applies to every statement on the server.
func (rt *Router) sessionTimeoutSuggestions(ctx context.Context, engine string) []sessionTimeout {
	cfg := rt.runtimeSettings.DBSessions(ctx)
	if engine == store.EnginePostgres {
		return []sessionTimeout{
			{Name: "idle_in_transaction_session_timeout", Suggested: strconv.Itoa(cfg.IdleTxTimeoutMs)},
			{Name: "statement_timeout", Suggested: strconv.Itoa(cfg.StatementTimeoutMs), Optional: true,
				Note: "Cancels every longer statement, including migrations, index builds, reports and data checks."},
		}
	}
	return []sessionTimeout{{Name: "innodb_lock_wait_timeout", Suggested: strconv.Itoa(cfg.LockWaitTimeoutSeconds)}}
}

// handleSetDatabaseSessionTimeouts handles POST /api/v1/databases/{name}/sessions/timeouts. It refuses when a
// value differs from the one shown, then stages and applies, which restarts the database. Posting the old values undoes it.
func (rt *Router) handleSetDatabaseSessionTimeouts(w http.ResponseWriter, r *http.Request) {
	var req sessionTimeoutsRequest
	if !decodeReq(w, r, &req) {
		return
	}
	s, ok := rt.paramsStore(w)
	if !ok {
		return
	}
	d, p, ok := rt.loadParamsDatabase(w, r, s)
	if !ok {
		return
	}
	allowed := map[string]bool{}
	if d.Engine == store.EnginePostgres || d.Engine == store.EngineMySQL || d.Engine == store.EngineMariaDB {
		for _, t := range rt.sessionTimeoutSuggestions(r.Context(), d.Engine) {
			allowed[t.Name] = true
		}
	}
	if len(req.Set) == 0 {
		writeError(w, http.StatusBadRequest, "set at least one timeout")
		return
	}
	if p.PendingRaw != nil {
		writeError(w, http.StatusConflict, "other parameter changes are staged for this database: apply or discard them first")
		return
	}
	// Applying restarts the database, so locks and protection refuse before anything is saved.
	if rt.refuseIfEmergencyLocked(w, r) || rt.refuseProtectedDatabase(w, r, d.Name) {
		return
	}
	change := stageDatabaseParamsRequest{Set: map[string]string{}}
	resp := sessionTimeoutsResponse{Database: d.Name, Changes: []sessionTimeoutChange{}}
	for name, value := range req.Set {
		if !allowed[name] {
			writeError(w, http.StatusBadRequest, name+" is not a session timeout of this engine")
			return
		}
		old, shown := req.Expected[name]
		if !shown || old != p.Applied[name] {
			writeError(w, http.StatusConflict, name+" is not the value you were shown: reload and confirm again")
			return
		}
		if value == "" {
			change.Unset = append(change.Unset, name)
		} else {
			change.Set[name] = value
		}
		resp.Changes = append(resp.Changes, sessionTimeoutChange{Name: name, Old: old, New: value})
	}
	sort.Slice(resp.Changes, func(i, j int) bool { return resp.Changes[i].Name < resp.Changes[j].Name })
	next, err := nextParamSet(d.Engine, p, change, rt.paramsLimits(r.Context(), d))
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if req.DryRun {
		writeJSON(w, http.StatusOK, resp)
		return
	}
	if !req.Confirm {
		writeError(w, http.StatusBadRequest, "applying restarts the database: send confirm true to proceed")
		return
	}
	// Staging and applying finish together even if the caller leaves.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), rt.runtimeSettings.DBSessions(r.Context()).Timeout)
	defer cancel()
	if err := s.StageDatabaseEngineParams(ctx, d.Name, next, rt.accessActor(r).name, nil); err != nil {
		rt.writeParamsConflict(w, err, "api: stage session timeouts failed", d.Name)
		return
	}
	applied := false
	// A set left staged would be applied by the next start, although this request answered with an error.
	defer func() {
		if !applied {
			rt.discardStagedTimeouts(r.Context(), s, d.Name, next)
		}
	}()
	staged, err := s.GetDatabaseEngineParams(ctx, d.Name)
	if err != nil {
		rt.internalError(w, "api: reload database params failed", err, slog.String("name", d.Name))
		return
	}
	// The applied set differs when another apply landed between the check and the stage.
	if staged.PendingRaw != nil && maps.Equal(staged.Applied, p.Applied) {
		if applied, err = s.ApplyDatabaseEngineParams(ctx, d.Name, *staged.PendingRaw); err != nil {
			rt.internalError(w, "api: apply session timeouts failed", err, slog.String("name", d.Name))
			return
		}
	}
	if !applied {
		writeError(w, http.StatusConflict, "the parameters changed meanwhile: reload and try again")
		return
	}
	rt.auditDatabaseParams(r, AuditActionDatabaseParamsApply, AbilityWriteSensitive, http.MethodPost, d.Name, next)
	viewerOverviews.invalidate(d.Name)
	resp.Applied = true
	writeJSON(w, http.StatusOK, resp)
}

// discardStagedTimeouts drops the set this request staged and leaves any other staged set alone.
func (rt *Router) discardStagedTimeouts(ctx context.Context, s databaseParamsStore, name string, next map[string]string) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), rt.runtimeSettings.DBSessions(ctx).Timeout)
	defer cancel()
	p, err := s.GetDatabaseEngineParams(ctx, name)
	if err == nil && p.PendingRaw != nil && maps.Equal(p.Pending, next) {
		err = s.DiscardDatabaseEngineParams(ctx, name, p.PendingRaw)
	}
	if err != nil {
		rt.logger.Warn("api: discard session timeouts failed", slog.String("error", err.Error()), slog.String("name", name))
	}
}

// refuseProtectedDatabase refuses a restart from here in a protected environment. A failed lookup refuses too.
func (rt *Router) refuseProtectedDatabase(w http.ResponseWriter, r *http.Request, name string) bool {
	env, err := rt.environmentForResource(r.Context(), resourcePrefixDatabase, name)
	if err != nil {
		rt.internalError(w, "api: check database environment failed", err, slog.String("name", name))
		return true
	}
	if env == nil || !env.Protected {
		return false
	}
	writeError(w, http.StatusConflict, "this database is in a protected environment: parameters are not applied now, a staged set takes effect at the next restart or start")
	return true
}
