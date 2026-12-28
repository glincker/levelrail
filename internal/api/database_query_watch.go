package api

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/glincker/levelrail/internal/alerting"
	"github.com/glincker/levelrail/internal/dbauthz"
	"github.com/glincker/levelrail/internal/dbviewer"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

// QueryWatchStore is the watch half of the console store. *store.DB satisfies it.
type QueryWatchStore interface {
	SaveDatabaseQueryWatch(ctx context.Context, w store.DatabaseQueryWatch, maxPerDB int) (store.DatabaseQueryWatch, error)
	ListDatabaseQueryWatches(ctx context.Context, database string) ([]store.DatabaseQueryWatch, error)
	RecordDatabaseQueryWatchRun(ctx context.Context, id string, version int64, state string, value *float64, runErr string, at time.Time) (bool, error)
	DeleteDatabaseQueryWatch(ctx context.Context, database, savedQueryID, principalType, principalID string) error
	GetDatabaseSavedQueryByID(ctx context.Context, database, id string) (store.DatabaseSavedQuery, error)
}

// Failure reasons shown as a watch's state detail. They never carry database text, which could echo data.
const (
	watchErrRefused  = "query is not read only"
	watchErrTimeout  = "query timed out"
	watchErrDown     = "database is not reachable"
	watchErrNoValue  = "query returned no number"
	watchErrDenied   = "watch owner may no longer query this database"
	watchErrDatabase = "database returned an error"
)

// watchQueryPattern is the interactive query route; a watch run holds the same production gate.
const watchQueryPattern = "POST /api/v1/databases/{name}/query"

type queryWatchRequest struct {
	Interval  string  `json:"interval"`
	Condition string  `json:"condition"`
	Threshold float64 `json:"threshold"`
	Enabled   *bool   `json:"enabled,omitempty"`
}

type queryWatchResource struct {
	SavedQueryID   string   `json:"saved_query_id"`
	SavedQueryName string   `json:"saved_query_name"`
	Interval       string   `json:"interval"`
	Condition      string   `json:"condition"`
	Threshold      float64  `json:"threshold"`
	Enabled        bool     `json:"enabled"`
	State          string   `json:"state"`
	LastValue      *float64 `json:"last_value,omitempty"`
	LastError      string   `json:"last_error,omitempty"`
	LastRunAt      string   `json:"last_run_at,omitempty"`
}

func (rt *Router) queryWatches() QueryWatchStore {
	// ref: c018871a7f6d
	s, _ := rt.dbQueries.(QueryWatchStore)
	return s
}

func watchResource(w store.DatabaseQueryWatch, name string) queryWatchResource {
	out := queryWatchResource{
		SavedQueryID: w.SavedQueryID, SavedQueryName: name, Interval: w.Interval.String(), Condition: w.Comparator,
		Threshold: w.Threshold, Enabled: w.Enabled, State: w.State, LastValue: w.LastValue, LastError: w.LastError,
	}
	// The stored state is the last verdict; a failed last run shows as error without changing it.
	if w.LastError != "" {
		out.State = store.QueryWatchError
	}
	if !w.LastRunAt.IsZero() {
		out.LastRunAt = w.LastRunAt.UTC().Format(time.RFC3339)
	}
	return out
}

// handleListDatabaseQueryWatches handles GET /api/v1/databases/{name}/query-watches.
// Lists your watched saved queries of a database with their state, never the statement. Administrators see all.
func (rt *Router) handleListDatabaseQueryWatches(w http.ResponseWriter, r *http.Request) {
	st := rt.queryWatches()
	if st == nil {
		writeError(w, http.StatusNotImplemented, "query watches are not available on this control plane")
		return
	}
	pt, pid, abilities, err := rt.callerPrincipal(r)
	if err != nil {
		writeError(w, http.StatusUnauthorized, "not authenticated")
		return
	}
	admin := hasAbility(abilities, AbilityRoot)
	name := r.PathValue("name")
	rows, err := st.ListDatabaseQueryWatches(r.Context(), name)
	if err != nil {
		rt.internalError(w, "api: list database query watches failed", err, slog.String("name", name))
		return
	}
	out := make([]queryWatchResource, 0, len(rows))
	for _, row := range rows {
		// Everyone sees their own watches; only an administrator sees the rest.
		if !admin && (row.PrincipalType != pt || row.PrincipalID != pid) {
			continue
		}
		label := ""
		if q, err := st.GetDatabaseSavedQueryByID(r.Context(), name, row.SavedQueryID); err == nil {
			label = q.Name
		}
		out = append(out, watchResource(row, label))
	}
	writeJSON(w, http.StatusOK, out)
}

// handlePutDatabaseQueryWatch watches a saved query and alerts on a condition.
// handlePutDatabaseQueryWatch handles PUT /api/v1/databases/{name}/saved-queries/{id}/watch.
// Watches one of your saved queries on an interval and alerts when its first cell meets a condition.
func (rt *Router) handlePutDatabaseQueryWatch(w http.ResponseWriter, r *http.Request) {
	pt, pid, ok := rt.queryOwner(w, r)
	if !ok {
		return
	}
	st := rt.queryWatches()
	if st == nil {
		writeError(w, http.StatusNotImplemented, "query watches are not available on this control plane")
		return
	}
	req, ok := decodeJSON[queryWatchRequest](w, r, queryBodyMargin)
	if !ok {
		return
	}
	limits := rt.runtimeSettings.QueryWatchLimits(r.Context())
	interval, err := time.ParseDuration(req.Interval)
	if err != nil || interval < limits.MinInterval {
		writeError(w, http.StatusBadRequest, "interval must be a duration of at least "+limits.MinInterval.String())
		return
	}
	if !dbviewer.WatchValidCondition(req.Condition) {
		writeError(w, http.StatusBadRequest, dbviewer.ErrWatchBadCondition.Error())
		return
	}
	name, id := r.PathValue("name"), r.PathValue("id")
	desired, err := rt.databases.GetDesiredDatabase(r.Context(), name)
	if errors.Is(err, store.ErrDatabaseNotFound) {
		writeError(w, http.StatusBadRequest, "only a database this platform runs can be watched")
		return
	}
	if err != nil {
		rt.internalError(w, "api: put query watch: load database failed", err, slog.String("name", name))
		return
	}
	dialect, supported := watchDialect(desired.Engine)
	if !supported {
		writeError(w, http.StatusBadRequest, "this engine has no SQL console, so its queries cannot be watched")
		return
	}
	owned, err := rt.dbQueries.ListDatabaseSavedQueries(r.Context(), name, pt, pid)
	if err != nil {
		rt.internalError(w, "api: put query watch: list saved queries failed", err, slog.String("name", name))
		return
	}
	var saved *store.DatabaseSavedQuery
	for i := range owned {
		if owned[i].ID == id {
			saved = &owned[i]
		}
	}
	if saved == nil {
		writeError(w, http.StatusNotFound, "saved query not found")
		return
	}
	if _, err := dbviewer.WatchCheckReadOnly(dialect, saved.SQL); err != nil {
		writeError(w, http.StatusBadRequest, "only a read only SELECT can be watched")
		return
	}
	enabled := req.Enabled == nil || *req.Enabled
	saved2, err := st.SaveDatabaseQueryWatch(r.Context(), store.DatabaseQueryWatch{
		DatabaseName: name, SavedQueryID: id, PrincipalType: pt, PrincipalID: pid,
		Interval: interval, Comparator: req.Condition, Threshold: req.Threshold, Enabled: enabled,
	}, limits.MaxPerDB)
	if errors.Is(err, store.ErrQueryWatchLimit) {
		writeError(w, http.StatusConflict, "this database already has the most watches it may have")
		return
	}
	if errors.Is(err, store.ErrDatabaseNotFound) {
		writeError(w, http.StatusBadRequest, "only a database this platform runs can be watched")
		return
	}
	if err != nil {
		rt.internalError(w, "api: put query watch failed", err, slog.String("name", name))
		return
	}
	writeJSON(w, http.StatusOK, watchResource(saved2, saved.Name))
}

// handleDeleteDatabaseQueryWatch handles DELETE /api/v1/databases/{name}/saved-queries/{id}/watch.
// Stops watching a saved query and clears its alert state. Only the watch owner or an administrator may.
func (rt *Router) handleDeleteDatabaseQueryWatch(w http.ResponseWriter, r *http.Request) {
	pt, pid, abilities, err := rt.callerPrincipal(r)
	if err != nil {
		writeError(w, http.StatusUnauthorized, "not authenticated")
		return
	}
	st := rt.queryWatches()
	if st == nil {
		writeError(w, http.StatusNotImplemented, "query watches are not available on this control plane")
		return
	}
	if hasAbility(abilities, AbilityRoot) {
		pt, pid = "", ""
	}
	err = st.DeleteDatabaseQueryWatch(r.Context(), r.PathValue("name"), r.PathValue("id"), pt, pid)
	if errors.Is(err, store.ErrQueryWatchNotFound) {
		writeError(w, http.StatusNotFound, "watch not found")
		return
	}
	if err != nil {
		rt.internalError(w, "api: delete query watch failed", err, slog.String("name", r.PathValue("name")))
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func watchDialect(engine string) (dbviewer.Dialect, bool) {
	switch engine {
	case store.EnginePostgres:
		return dbviewer.DialectPostgres, true
	case store.EngineMySQL:
		return dbviewer.DialectMySQL, true
	case store.EngineMariaDB:
		return dbviewer.DialectMariaDB, true
	case store.EngineClickHouse:
		return dbviewer.DialectClickHouse, true
	}
	return "", false
}

// QueryWatchBreaches runs the watches that are due, oldest run first, within the pass budget, then reports
// those whose condition holds. It is the alert engine's source, so scheduling follows the engine tick.
func (rt *Router) QueryWatchBreaches(ctx context.Context, now time.Time) ([]alerting.QueryWatchBreach, error) {
	st := rt.queryWatches()
	if st == nil {
		return nil, nil
	}
	watches, err := st.ListDatabaseQueryWatches(ctx, "")
	if err != nil {
		return nil, err
	}
	limits := rt.runtimeSettings.QueryWatchLimits(ctx)
	deadline := time.Now().Add(limits.PassBudget)
	runs := 0
	var out []alerting.QueryWatchBreach
	for _, w := range watches {
		if !w.Enabled {
			continue
		}
		due := w.LastRunAt.IsZero() || now.Sub(w.LastRunAt) >= w.Interval
		if due && runs < limits.MaxPerPass && time.Now().Before(deadline) && ctx.Err() == nil {
			runs++
			w = rt.runQueryWatch(ctx, st, w, limits, now)
		}
		if w.State == store.QueryWatchFiring && w.LastValue != nil {
			out = append(out, alerting.QueryWatchBreach{WatchID: w.ID, Condition: w.Comparator, Threshold: w.Threshold})
		}
	}
	return out, nil
}

// runQueryWatch measures one watch through the console's read only path. A failed run keeps the previous
// verdict and value, so it neither fires nor clears the alert, except a denied owner, which clears it.
func (rt *Router) runQueryWatch(ctx context.Context, st QueryWatchStore, w store.DatabaseQueryWatch, limits runtimesettings.QueryWatchLimits, now time.Time) store.DatabaseQueryWatch {
	value, reason := rt.measureWatch(ctx, st, w, limits)
	state, errText := store.QueryWatchOK, ""
	var recorded *float64
	switch {
	case reason != "":
		state, errText = w.State, reason
		if reason == watchErrDenied {
			// A watch nobody may run must not hold the platform alert open.
			state = store.QueryWatchOK
		}
	default:
		recorded = &value
		if dbviewer.WatchHolds(w.Comparator, w.Threshold, value, w.LastValue) {
			state = store.QueryWatchFiring
		}
	}
	applied, err := st.RecordDatabaseQueryWatchRun(ctx, w.ID, w.SettingsVersion, state, recorded, errText, now)
	if err != nil {
		rt.logger.Warn("api: record query watch run failed", slog.String("database", w.DatabaseName), slog.String("error", err.Error()))
		return w
	}
	if !applied {
		// The settings changed while this run was measuring; its result belongs to the old settings.
		w.State = store.QueryWatchPending
		return w
	}
	w.State, w.LastError, w.LastRunAt = state, errText, now
	if recorded != nil {
		w.PrevValue, w.LastValue = w.LastValue, recorded
	}
	return w
}

func (rt *Router) measureWatch(ctx context.Context, st QueryWatchStore, w store.DatabaseQueryWatch, limits runtimesettings.QueryWatchLimits) (float64, string) {
	desired, err := rt.databases.GetDesiredDatabase(ctx, w.DatabaseName)
	if err != nil || rt.execRuntime == nil {
		return 0, watchErrDown
	}
	dialect, supported := watchDialect(desired.Engine)
	if !supported {
		return 0, watchErrRefused
	}
	saved, err := st.GetDatabaseSavedQueryByID(ctx, w.DatabaseName, w.SavedQueryID)
	if err != nil || saved.PrincipalType != w.PrincipalType || saved.PrincipalID != w.PrincipalID {
		return 0, watchErrRefused
	}
	if !rt.watchOwnerMayQuery(ctx, w) {
		return 0, watchErrDenied
	}
	stmt, err := dbviewer.WatchCheckReadOnly(dialect, saved.SQL)
	if err != nil {
		return 0, watchErrRefused
	}
	nodeRuntime, err := rt.execRuntime(desired.NodeID)
	if err != nil {
		return 0, watchErrDown
	}
	state, err := nodeRuntime.InspectByName(ctx, databaseContainerName(w.DatabaseName))
	if err != nil || state == nil || !state.Running {
		return 0, watchErrDown
	}
	lim := rt.databaseViewerLimits(ctx)
	lim.MaxRows = min(lim.MaxRows, limits.MaxRows)
	lim.Timeout = min(lim.Timeout, limits.Timeout)
	target := dbviewer.Target{
		Exec: nodeRuntime, ContainerID: state.ID, Dialect: dialect, Limits: lim,
		SuperuserReads: rt.runtimeSettings.ExplorerSuperuserReads(ctx),
	}
	start := time.Now()
	res, err := target.Run(ctx, stmt, false)
	elapsed := time.Since(start).Milliseconds()
	switch {
	case errors.Is(err, dbviewer.ErrTimeout):
		rt.recordWatchRun(ctx, w, saved.SQL, false, watchErrTimeout, elapsed, 0)
		return 0, watchErrTimeout
	case err != nil:
		rt.recordWatchRun(ctx, w, saved.SQL, false, watchErrDatabase, elapsed, 0)
		return 0, watchErrDatabase
	}
	rt.recordWatchRun(ctx, w, saved.SQL, true, "", elapsed, res.RowCount)
	v, err := dbviewer.WatchFirstCell(res)
	if err != nil {
		return 0, watchErrNoValue
	}
	return v, ""
}

// recordWatchRun writes a scheduled run to the console's query history under the watch owner, like a console run.
func (rt *Router) recordWatchRun(ctx context.Context, w store.DatabaseQueryWatch, stmt string, ok bool, errMsg string, durationMs int64, rows int) {
	if rt.dbQueries == nil {
		return
	}
	_, err := rt.dbQueries.AddDatabaseQueryHistory(ctx, store.DatabaseQueryHistory{
		DatabaseName: w.DatabaseName, PrincipalType: w.PrincipalType, PrincipalID: w.PrincipalID, Mode: "watch", SQL: stmt,
		OK: ok, Error: errMsg, DurationMs: durationMs, RowCount: rows,
	}, dbviewer.HistoryKeepFromEnv(nil))
	if err != nil {
		rt.logger.Warn("api: record query watch history failed", slog.String("database", w.DatabaseName), slog.String("error", err.Error()))
	}
}

// watchOwnerMayQuery re-resolves the watch owner on every run: a deleted, revoked or demoted principal,
// or one the database policy now denies, can no longer reach the data through a watch.
func (rt *Router) watchOwnerMayQuery(ctx context.Context, w store.DatabaseQueryWatch) bool {
	abilities, ok := rt.watchOwnerAbilities(ctx, w)
	if !ok || rt.policies == nil {
		return false
	}
	resolver := &dbauthz.Resolver{Engine: &dbPolicyEngine{rt: rt}}
	d, err := resolver.Resolve(ctx, dbauthz.Caller{PrincipalType: w.PrincipalType, PrincipalID: w.PrincipalID, Abilities: abilities}, dbauthz.ResourcePrefix+w.DatabaseName, dbauthz.ActionQuery)
	return err == nil && d.Allowed
}

// watchOwnerAbilities loads the owner's current abilities; a missing, revoked or expired principal has none.
// An agent token must also hold production approval when the watched database is production, as in the query API.
func (rt *Router) watchOwnerAbilities(ctx context.Context, w store.DatabaseQueryWatch) ([]string, bool) {
	principalType, principalID := w.PrincipalType, w.PrincipalID
	switch principalType {
	case store.PrincipalTypeUser:
		if rt.auth == nil {
			return nil, false
		}
		user, err := rt.auth.GetUserByID(ctx, principalID)
		if err != nil || rt.accountDisabled(ctx, principalID) {
			return nil, false
		}
		return user.Abilities, true
	case store.PrincipalTypeToken:
		if rt.tokens == nil {
			return nil, false
		}
		rec, err := rt.tokens.GetAPITokenByID(ctx, principalID)
		if err != nil || rec.RevokedAt != nil || (rec.ExpiresAt != nil && !rec.ExpiresAt.After(time.Now())) {
			return nil, false
		}
		if gone, err := rt.tokenOwnerGone(ctx, rec); gone || err != nil {
			return nil, false
		}
		if rt.agents != nil {
			if err := rt.bindAgent(ctx, rec); err != nil {
				return nil, false
			}
			var refusal string
			var err error
			if rt.aiControl != nil && rec.AgentName != "" {
				refusal, err = rt.agentAccessRefusal(ctx, rec, agentRequest{
					Ability: AbilityReadSensitive, Method: http.MethodPost, Pattern: watchQueryPattern, ResourceKind: "database", ResourceName: w.DatabaseName,
				})
			}
			if err != nil || refusal != "" {
				return nil, false
			}
		}
		if rec.RevokedAt != nil {
			return nil, false
		}
		return rt.clampToOwnerAbilities(ctx, rec.OwnerUserID, rec.Abilities), true
	}
	return nil, false
}
