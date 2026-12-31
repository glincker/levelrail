package api

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/dbadvisor"
	"github.com/glincker/levelrail/internal/dbauthz"
	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/footprint"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

const (
	queriesOK          = "ok"
	queriesUnknown     = "unknown"
	queriesNoAccess    = "no_access"
	queriesNoBaseline  = "no_baseline"
	queriesUnavailable = "statements_unavailable"
	queriesReset       = "stats_reset"
	queriesUnreachable = "database_unreachable"

	queriesNew    = "new"
	queriesSlower = "slower"

	latestDeploy = "latest"

	// Bounds memory if a database answers with far more than the row cap allows.
	statementReadMaxBytes = 64 << 20
)

type statementSnapshotStore interface {
	SaveStatementSnapshot(ctx context.Context, s store.StatementSnapshot, keep int) error
	GetStatementSnapshot(ctx context.Context, deployID, database string) (store.StatementSnapshot, bool, error)
	NextStatementSnapshot(ctx context.Context, app, database, at string) (store.StatementSnapshot, bool, error)
	NewestDeployAttemptIDs(ctx context.Context, services []string) (map[string]string, error)
	GetDeployAttempt(ctx context.Context, id string) (*store.DeployAttempt, error)
}

type deployQueryStatement struct {
	ID           string   `json:"id"`
	Query        string   `json:"query"`
	Change       string   `json:"change"`
	Calls        int64    `json:"calls"`
	MeanMs       float64  `json:"mean_ms"`
	BeforeMeanMs *float64 `json:"before_mean_ms"`
	addedMs      float64
}

type deployQueryDatabase struct {
	Database   string                 `json:"database"`
	Status     string                 `json:"status"`
	ReasonCode string                 `json:"reason_code,omitempty"`
	BaselineAt *string                `json:"baseline_at"`
	UntilAt    *string                `json:"until_at"`
	Compared   int                    `json:"compared"`
	Statements []deployQueryStatement `json:"statements"`
}

type deployQueriesResponse struct {
	App       string                `json:"app"`
	DeployID  string                `json:"deploy_id"`
	MinCalls  int                   `json:"min_calls"`
	Databases []deployQueryDatabase `json:"databases"`
}

type statementRules struct {
	minCalls      int64
	slowerPercent float64
	minDeltaMs    float64
}

// compareStatements reports what got new or slower between the snapshot and end. reset means the
// counters went backwards, so nothing can be claimed.
func compareStatements(base, end store.StatementSnapshot, rules statementRules) (out []deployQueryStatement, compared int, reset bool) {
	// ref: ef3e0001e6c9
	haveReset := base.StatsReset != "" && end.StatsReset != ""
	if haveReset && base.StatsReset != end.StatsReset {
		return nil, 0, true
	}
	before := make(map[string]store.StatementCounter, len(base.Statements))
	for _, s := range base.Statements {
		before[s.ID] = s
	}
	out = []deployQueryStatement{}
	for _, now := range end.Statements {
		old, seen := before[now.ID]
		calls := now.Calls - old.Calls
		if calls < 0 {
			if !haveReset {
				return nil, 0, true
			}
			continue // evicted and counted again
		}
		if calls < rules.minCalls {
			continue
		}
		compared++
		mean := (now.TotalMS - old.TotalMS) / float64(calls)
		st := deployQueryStatement{ID: now.ID, Query: now.Query, Calls: calls, MeanMs: mean}
		switch {
		case !seen:
			// A cut snapshot cannot show that a statement did not exist before.
			if base.Truncated {
				continue
			}
			st.Change, st.addedMs = queriesNew, mean*float64(calls)
		case old.Calls >= rules.minCalls:
			was := old.TotalMS / float64(old.Calls)
			if mean < was*rules.slowerPercent/100 || mean-was < rules.minDeltaMs {
				continue
			}
			st.Change, st.BeforeMeanMs, st.addedMs = queriesSlower, &was, (mean-was)*float64(calls)
		default:
			continue
		}
		out = append(out, st)
	}
	slices.SortFunc(out, func(a, b deployQueryStatement) int {
		return cmp.Or(cmp.Compare(b.addedMs, a.addedMs), cmp.Compare(a.ID, b.ID))
	})
	return out, compared, false
}

func statementSnapshotSQL(limit int) string {
	return `SELECT COALESCE(json_agg(t), '[]'::json) FROM (
SELECT queryid::text AS id, sum(calls)::bigint AS calls, sum(total_exec_time) AS total_ms, left(min(query), 1024) AS query
FROM pg_stat_statements
WHERE dbid = (SELECT oid FROM pg_database WHERE datname = current_database()) AND queryid IS NOT NULL
  AND query ~* '^\s*(/\*.*\*/\s*)?(select|insert|update|delete|with)\M'
  AND query NOT LIKE '%pg_stat_statements%'
GROUP BY queryid ORDER BY sum(calls) DESC LIMIT ` + strconv.Itoa(limit+1) + `) t;`
}

const statementResetSQL = `SELECT json_build_object('reset', stats_reset::text) FROM pg_stat_statements_info;`

// ownerReadCommand runs as the database's own login: the explorer login sees no other login's statements.
// Only constants of this file reach it, on stdin, in a read only session.
func ownerReadCommand(timeout time.Duration) []string {
	ms := strconv.FormatInt(timeout.Milliseconds(), 10)
	return []string{"sh", "-c", `PGOPTIONS="-c default_transaction_read_only=on -c statement_timeout=` + ms + ` -c lock_timeout=` + ms +
		`" exec psql -X -q -A -t --no-password -v ON_ERROR_STOP=1 -U "$POSTGRES_USER" "$POSTGRES_USER"`}
}

func ownerReadJSON(ctx context.Context, runtime docker.Runtime, containerID, sql string, timeout time.Duration, dst any) error {
	out, err := runtime.ExecWithInput(ctx, containerID, ownerReadCommand(timeout), strings.NewReader(sql))
	if err != nil {
		return err
	}
	defer func() { _ = out.Close() }()
	body, err := io.ReadAll(io.LimitReader(out, statementReadMaxBytes))
	if err != nil {
		return err
	}
	return json.Unmarshal(body, dst)
}

// readStatementCounters reads a database's counters now; reason says why none could be read.
func (rt *Router) readStatementCounters(ctx context.Context, d store.DesiredDatabase) (snap store.StatementSnapshot, reason string) {
	if rt.execRuntime == nil {
		return snap, queriesUnreachable
	}
	runtime, err := rt.execRuntime(d.NodeID)
	if err != nil {
		return snap, queriesUnreachable
	}
	timeout := rt.runtimeSettings.Advisor(ctx).Timeout
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	state, err := runtime.InspectByName(ctx, databaseContainerName(d.Name))
	if err != nil || state == nil || !state.Running {
		return snap, queriesUnreachable
	}
	limit := rt.runtimeSettings.Int(ctx, runtimesettings.KeyDeployQueriesMaxRows)
	var rows []store.StatementCounter
	if err := ownerReadJSON(ctx, runtime, state.ID, statementSnapshotSQL(limit), timeout, &rows); err != nil {
		rt.logger.Debug("api: deploy queries: read failed", slog.String("error", err.Error()), slog.String("name", d.Name))
		if strings.Contains(err.Error(), "pg_stat_statements") {
			return snap, queriesUnavailable
		}
		return snap, queriesUnreachable
	}
	if len(rows) > limit {
		rows, snap.Truncated = rows[:limit], true
	}
	for i := range rows {
		rows[i].Query = dbadvisor.MaskStatement(rows[i].Query)
	}
	var info struct {
		Reset string `json:"reset"`
	}
	// The info view is new in PostgreSQL 14; without it a reset shows as counters going backwards.
	if err := ownerReadJSON(ctx, runtime, state.ID, statementResetSQL, timeout, &info); err == nil {
		snap.StatsReset = info.Reset
	}
	snap.Database, snap.Statements, snap.CapturedAt = d.Name, rows, time.Now().UTC().Format(time.RFC3339Nano)
	return snap, ""
}

// linkedPostgres lists the managed PostgreSQL databases an app uses.
func linkedPostgres(svc *store.DesiredService, dbs map[string]store.DesiredDatabase) []store.DesiredDatabase {
	var names []string
	for _, ref := range databaseEnvRefs(svc) {
		names = append(names, ref.Database)
	}
	slices.Sort(names)
	var out []store.DesiredDatabase
	for _, n := range slices.Compact(names) {
		if d, ok := dbs[n]; ok && d.Engine == store.EnginePostgres {
			out = append(out, d)
		}
	}
	return out
}

func (rt *Router) databasesByName(ctx context.Context) (map[string]store.DesiredDatabase, error) {
	list, err := rt.databases.ListDesiredDatabases(ctx)
	if err != nil {
		return nil, err
	}
	out := make(map[string]store.DesiredDatabase, len(list))
	for _, d := range list {
		out[d.Name] = d
	}
	return out, nil
}

// RunDeployQuerySampler records the statement counters of linked databases when a deploy starts.
func (rt *Router) RunDeployQuerySampler(ctx context.Context) {
	ss, ok := rt.databases.(statementSnapshotStore)
	if !ok || rt.apps == nil || rt.runtimeSettings == nil || rt.execRuntime == nil {
		return
	}
	every := func(ctx context.Context) time.Duration {
		return time.Duration(rt.runtimeSettings.Int(ctx, runtimesettings.KeyDeployQueriesSampleSec)) * time.Second
	}
	footprint.AfterVar(ctx, every(ctx), every, func(ctx context.Context) {
		if err := rt.sampleDeployQueries(ctx, ss, time.Now()); err != nil {
			rt.logger.Warn("api: deploy queries: sample failed", slog.String("error", err.Error()))
		}
	})
}

func (rt *Router) sampleDeployQueries(ctx context.Context, ss statementSnapshotStore, now time.Time) error {
	dbs, err := rt.databasesByName(ctx)
	if err != nil {
		return err
	}
	apps, err := rt.apps.ListDesiredServices(ctx)
	if err != nil {
		return err
	}
	linked := map[string][]store.DesiredDatabase{}
	var names []string
	for i := range apps {
		if l := linkedPostgres(&apps[i], dbs); len(l) > 0 {
			linked[apps[i].Name], names = l, append(names, apps[i].Name)
		}
	}
	newest, err := ss.NewestDeployAttemptIDs(ctx, names)
	if err != nil {
		return err
	}
	window := time.Duration(rt.runtimeSettings.Int(ctx, runtimesettings.KeyDeployQueriesWindowSec)) * time.Second
	keep := rt.runtimeSettings.Int(ctx, runtimesettings.KeyDeployQueriesKeep)
	loads := make([]func() error, 0, len(newest))
	for app, id := range newest {
		loads = append(loads, func() error {
			attempt, err := ss.GetDeployAttempt(ctx, id)
			if err == nil && now.Sub(attempt.StartedAt) <= window {
				rt.sampleAppQueries(ctx, ss, app, id, linked[app], now, keep)
			}
			return nil
		})
	}
	return runBounded(rt.bulkLimit(ctx, runtimesettings.KeyBulkConcurrency), loads...)
}

// sampleAppQueries records the databases of one deploy. A failure is logged, so it cannot hold back other apps.
func (rt *Router) sampleAppQueries(ctx context.Context, ss statementSnapshotStore, app, id string, dbs []store.DesiredDatabase, now time.Time, keep int) {
	for _, d := range dbs {
		if _, found, err := ss.GetStatementSnapshot(ctx, id, d.Name); err != nil || found {
			continue
		}
		snap, reason := rt.readStatementCounters(ctx, d)
		if reason == queriesUnreachable {
			continue // tried again on the next tick, within the window
		}
		if reason != "" {
			snap = store.StatementSnapshot{Database: d.Name, Reason: reason, CapturedAt: now.UTC().Format(time.RFC3339Nano)}
		}
		snap.DeployID, snap.App = id, app
		if err := ss.SaveStatementSnapshot(ctx, snap, keep); err != nil {
			rt.logger.Warn("api: deploy queries: save failed", slog.String("error", err.Error()), slog.String("name", app), slog.String("database", d.Name))
		}
	}
}

// registerDeployQueryRoutes registers the statement comparison; each database is checked again in the handler.
func (rt *Router) registerDeployQueryRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/apps/{name}/deploys/{deployId}/queries", rt.requireAbilityForResource(AbilityReadSensitive, appResourceFromPath, rt.handleGetDeployQueries))
}

// handleGetDeployQueries says which statements of the app's databases got new or slower since a deploy.
func (rt *Router) handleGetDeployQueries(w http.ResponseWriter, r *http.Request) {
	ss, ok := rt.databases.(statementSnapshotStore)
	if !ok {
		writeError(w, http.StatusNotImplemented, "statement comparison is not available on this control plane")
		return
	}
	ctx := r.Context()
	svc, ok := rt.loadExecApp(w, r, r.PathValue("name"))
	if !ok {
		return
	}
	id := r.PathValue("deployId")
	if id == latestDeploy {
		newest, err := ss.NewestDeployAttemptIDs(ctx, []string{svc.Name})
		if err != nil {
			rt.internalError(w, "api: deploy queries: newest deploy", err)
			return
		}
		id = newest[svc.Name]
	}
	attempt, err := ss.GetDeployAttempt(ctx, id)
	if errors.Is(err, store.ErrDeployAttemptNotFound) || (err == nil && attempt.ServiceName != svc.Name) {
		writeError(w, http.StatusNotFound, "deploy not found")
		return
	}
	if err != nil {
		rt.internalError(w, "api: deploy queries: load deploy", err)
		return
	}
	dbs, err := rt.databasesByName(ctx)
	if err != nil {
		rt.internalError(w, "api: deploy queries: list databases", err)
		return
	}
	canSee, err := rt.databaseVisibilityFilter(r)
	if err != nil {
		rt.internalError(w, "api: deploy queries: resolve caller", err)
		return
	}
	rules := statementRules{
		minCalls:      int64(rt.runtimeSettings.Int(ctx, runtimesettings.KeyDeployQueriesMinCalls)),
		slowerPercent: float64(rt.runtimeSettings.Int(ctx, runtimesettings.KeyDeployQueriesSlowerPercent)),
		minDeltaMs:    float64(rt.runtimeSettings.Int(ctx, runtimesettings.KeyDeployQueriesMinDeltaMs)),
	}
	res := deployQueriesResponse{App: svc.Name, DeployID: id, MinCalls: int(rules.minCalls), Databases: []deployQueryDatabase{}}
	for _, d := range linkedPostgres(svc, dbs) {
		if !canSee(d.Name) {
			continue
		}
		allowed, err := rt.mayQueryStatements(r, d.Name)
		if err != nil {
			rt.internalError(w, "api: deploy queries: check access", err)
			return
		}
		out := deployQueryDatabase{Database: d.Name, Status: queriesUnknown, ReasonCode: queriesNoAccess, Statements: []deployQueryStatement{}}
		if allowed {
			if out, err = rt.databaseDeployQueries(ctx, ss, svc.Name, id, d, rules); err != nil {
				rt.internalError(w, "api: deploy queries: compare", err)
				return
			}
		}
		res.Databases = append(res.Databases, out)
	}
	writeJSON(w, http.StatusOK, res)
}

// mayQueryStatements asks what the advisor asks: statement text needs sensitive read and the query action.
func (rt *Router) mayQueryStatements(r *http.Request, database string) (bool, error) {
	denied, err := rt.firstDeniedRef(r, AbilityReadSensitive, []resourceRef{databaseRef(database)})
	if err != nil || denied != nil {
		return false, err
	}
	allowed, hidden := rt.dbActionVerdict(r, dbauthz.ActionQuery, database)
	return allowed && !hidden && rt.agentMayReachDatabase(r, AbilityReadSensitive, database), nil
}

func (rt *Router) databaseDeployQueries(ctx context.Context, ss statementSnapshotStore, app, deployID string, d store.DesiredDatabase, rules statementRules) (deployQueryDatabase, error) {
	out := deployQueryDatabase{Database: d.Name, Status: queriesUnknown, Statements: []deployQueryStatement{}}
	base, found, err := ss.GetStatementSnapshot(ctx, deployID, d.Name)
	if err != nil {
		return out, err
	}
	switch {
	case !found:
		out.ReasonCode = queriesNoBaseline
		return out, nil
	case base.Reason != "":
		out.ReasonCode = base.Reason
		return out, nil
	}
	out.BaselineAt = strOrNil(base.CapturedAt)
	end, found, err := ss.NextStatementSnapshot(ctx, app, d.Name, base.CapturedAt)
	if err != nil {
		return out, err
	}
	if !found {
		var reason string
		if end, reason = rt.readStatementCounters(ctx, d); reason != "" {
			out.ReasonCode = reason
			return out, nil
		}
	}
	out.UntilAt = strOrNil(end.CapturedAt)
	statements, compared, reset := compareStatements(base, end, rules)
	if reset {
		out.ReasonCode = queriesReset
		return out, nil
	}
	out.Status, out.Statements, out.Compared = queriesOK, statements, compared
	return out, nil
}
