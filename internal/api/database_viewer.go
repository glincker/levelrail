package api

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"github.com/glincker/levelrail/internal/dbviewer"
	"github.com/glincker/levelrail/internal/reconcile/database"
	"github.com/glincker/levelrail/internal/store"
)

// Credentials stay in the container: the control plane only execs the engine's own client there.
func (rt *Router) viewerTarget(w http.ResponseWriter, r *http.Request, wantKV bool) (dbviewer.Target, *store.DesiredDatabase, bool) {
	name := r.PathValue("name")
	desired, err := rt.databases.GetDesiredDatabase(r.Context(), name)
	if errors.Is(err, store.ErrDatabaseNotFound) {
		if t, d, found, ok := rt.externalViewerTarget(w, r, name, wantKV); found {
			return t, d, ok
		}
		writeError(w, http.StatusNotFound, "database not found")
		return dbviewer.Target{}, desired, false
	}
	if err != nil {
		rt.internalError(w, "api: database viewer: load database failed", err, slog.String("name", name))
		return dbviewer.Target{}, desired, false
	}

	var dialect dbviewer.Dialect
	switch desired.Engine {
	case store.EnginePostgres:
		dialect = dbviewer.DialectPostgres
	case store.EngineMySQL:
		dialect = dbviewer.DialectMySQL
	case store.EngineMariaDB:
		dialect = dbviewer.DialectMariaDB
	case store.EngineClickHouse:
		dialect = dbviewer.DialectClickHouse
	case store.EngineRedis, store.EngineKeyDB, store.EngineDragonfly, store.EngineValkey:
		if !wantKV {
			writeError(w, http.StatusBadRequest, "SQL console is not supported for engine "+desired.Engine)
			return dbviewer.Target{}, desired, false
		}
	default:
		writeError(w, http.StatusBadRequest, "database viewer is not supported for engine "+desired.Engine)
		return dbviewer.Target{}, desired, false
	}
	if wantKV && dialect != "" {
		writeError(w, http.StatusBadRequest, "key browser is not supported for engine "+desired.Engine)
		return dbviewer.Target{}, desired, false
	}

	if rt.execRuntime == nil {
		writeError(w, http.StatusNotImplemented, "exec is not configured on this control plane")
		return dbviewer.Target{}, desired, false
	}
	nodeRuntime, state, ok := rt.resolveDatabaseExecContainer(w, r, name, desired.NodeID)
	if !ok {
		return dbviewer.Target{}, desired, false
	}
	var reader string
	if dialect == dbviewer.DialectClickHouse {
		if reader, ok = rt.clickhouseReaderPassword(w, r, name); !ok {
			return dbviewer.Target{}, desired, false
		}
	}
	return dbviewer.Target{
		ReaderPassword: reader,

		Exec:        nodeRuntime,
		ContainerID: state.ID,
		Dialect:     dialect,
		Limits:      rt.databaseViewerLimits(r.Context()),

		SuperuserReads: rt.runtimeSettings.ExplorerSuperuserReads(r.Context()),
	}, desired, true
}

// clickhouseReaderPassword is empty when none is stored yet; dbviewer then refuses the read.
func (rt *Router) clickhouseReaderPassword(w http.ResponseWriter, r *http.Request, name string) (string, bool) {
	if rt.secrets == nil {
		return "", true
	}
	exists, err := rt.secrets.Exists(r.Context(), name, database.ClickHouseExplorerPasswordEnvKey)
	var password string
	if err == nil && exists {
		password, err = rt.secrets.Resolve(r.Context(), name, database.ClickHouseExplorerPasswordEnvKey)
	}
	if err != nil {
		rt.internalError(w, "api: database viewer: load explorer login failed", err, slog.String("name", name))
		return "", false
	}
	return password, true
}

// databaseViewerLimits reads the live settings so a change applies to the next query.
func (rt *Router) databaseViewerLimits(ctx context.Context) dbviewer.Limits {
	l := rt.runtimeSettings.DatabaseViewerLimits(ctx)
	return dbviewer.Limits{Timeout: l.Timeout, MaxRows: l.MaxRows, MaxBytes: l.MaxBytes,
		MaxCellBytes: l.MaxCellBytes, SchemaRows: l.SchemaRows, SQLBytes: l.SQLBytes, MaxMemoryBytes: l.MaxMemoryBytes}
}

// writeViewerError maps a dbviewer failure to a response. Database error
// text is shown to the caller; everything else is logged and generic.
func (rt *Router) writeViewerError(w http.ResponseWriter, context, name string, err error) {
	var qe *dbviewer.QueryError
	switch {
	case errors.Is(err, dbviewer.ErrOutcomeUnknown):
		rt.logger.Warn(context, slog.String("name", name), slog.String("error", err.Error()))
		writeCodedError(w, queryErrorStatus(err), "outcome_unknown", dbviewer.ErrOutcomeUnknown.Error())
	case errors.As(err, &qe):
		writeError(w, http.StatusBadRequest, qe.Message)
	case errors.Is(err, dbviewer.ErrTimeout):
		writeError(w, http.StatusRequestTimeout, err.Error())
	case errors.Is(err, dbviewer.ErrNotFound):
		writeError(w, http.StatusNotFound, "table, column, or key not found")
	case errors.Is(err, dbviewer.ErrBackslash), errors.Is(err, dbviewer.ErrNotAllowed):
		writeError(w, http.StatusBadRequest, err.Error())
	default:
		rt.internalError(w, context, err, slog.String("name", name))
	}
}

type databaseSchemaResponse struct {
	Engine  string                `json:"engine"`
	Schemas []dbviewer.SchemaNode `json:"schemas"`
	// TableLimit is the most tables one schema call returns; Truncated is
	// true when the database has at least that many.
	TableLimit int  `json:"table_limit"`
	Truncated  bool `json:"truncated"`
	// Limits tells the UI the server-side bounds it should explain.
	Limits databaseViewerLimits `json:"limits"`
	// CheckedAt is when this listing was read; Evidence is only set when
	// the listing is empty, so an empty result can be verified.
	CheckedAt string `json:"checked_at"`
	// Cached is true when the listing was reused from a recent read.
	Cached   bool               `json:"cached,omitempty"`
	Evidence *dbviewer.Evidence `json:"evidence,omitempty"`
}

type databaseViewerLimits struct {
	MaxRows      int `json:"max_rows"`
	MaxCellBytes int `json:"max_cell_bytes"`
	TimeoutMs    int `json:"timeout_ms"`
}

// schemaDetailOutline asks GET .../schema for tables without columns or
// indexes; each table's detail then comes from its structure route.
const schemaDetailOutline = "outline"

// handleGetDatabaseSchema handles GET /api/v1/databases/{name}/schema.
func (rt *Router) handleGetDatabaseSchema(w http.ResponseWriter, r *http.Request) {
	target, desired, ok := rt.viewerTarget(w, r, false)
	if !ok {
		return
	}
	load := target.Schema
	if r.URL.Query().Get("detail") == schemaDetailOutline {
		load = target.SchemaOutline
	}
	detail := r.URL.Query().Get("detail")
	v, age, hit, err := viewerOverviews.do(rt.viewerCacheTTL(r.Context()), desired.Name,
		desired.Name+"|"+target.ContainerID+"|schema|"+detail, func() (any, error) {
			nodes, err := load(r.Context())
			if err != nil {
				rt.writeViewerError(w, "api: database schema failed", desired.Name, err)
				return nil, errViewerLoadFailed
			}
			return nodes, nil
		})
	if err != nil {
		return
	}
	nodes, _ := v.([]dbviewer.SchemaNode)
	total := 0
	for _, n := range nodes {
		total += len(n.Tables)
	}
	resp := databaseSchemaResponse{
		Engine: desired.Engine, Schemas: nodes,
		CheckedAt:  time.Now().Add(-age).UTC().Format(time.RFC3339),
		Cached:     hit,
		TableLimit: target.Limits.SchemaRows, Truncated: total >= target.Limits.SchemaRows,
		Limits: databaseViewerLimits{
			MaxRows:      target.Limits.MaxRows,
			MaxCellBytes: target.Limits.MaxCellBytes,
			TimeoutMs:    int(target.Limits.Timeout.Milliseconds()),
		},
	}
	if total == 0 {
		if ev, err := target.Evidence(r.Context()); err == nil {
			resp.Evidence = &ev
		} else {
			rt.logger.Warn("api: database schema evidence failed", slog.String("name", desired.Name), slog.String("error", err.Error()))
		}
	}
	writeJSON(w, http.StatusOK, resp)
}

// handleGetDatabaseTableStructure handles GET
// /api/v1/databases/{name}/tables/{schema}/{table}/structure.
func (rt *Router) handleGetDatabaseTableStructure(w http.ResponseWriter, r *http.Request) {
	target, desired, ok := rt.viewerTarget(w, r, false)
	if !ok {
		return
	}
	st, err := target.TableStructure(r.Context(), r.PathValue("schema"), r.PathValue("table"))
	if err != nil {
		rt.writeViewerError(w, "api: database table structure failed", desired.Name, err)
		return
	}
	writeJSON(w, http.StatusOK, st)
}

// handleGetDatabaseTableRows handles GET
// /api/v1/databases/{name}/tables/{schema}/{table}/rows.
func (rt *Router) handleGetDatabaseTableRows(w http.ResponseWriter, r *http.Request) {
	target, desired, ok := rt.viewerTarget(w, r, false)
	if !ok {
		return
	}
	q := r.URL.Query()
	pq := dbviewer.PageQuery{
		Schema:       r.PathValue("schema"),
		Table:        r.PathValue("table"),
		SortColumn:   q.Get("sort"),
		SortDesc:     q.Get("dir") == "desc",
		FilterColumn: q.Get("filter_column"),
		FilterOp:     q.Get("filter_op"),
		FilterValue:  q.Get("filter_value"),
	}
	var err error
	if raw := q.Get("filters"); raw != "" {
		if err = json.Unmarshal([]byte(raw), &pq.Filters); err != nil {
			writeError(w, http.StatusBadRequest, "filters must be a JSON array of {column, op, value}")
			return
		}
	}
	if raw := q.Get("limit"); raw != "" {
		if pq.Limit, err = strconv.Atoi(raw); err != nil || pq.Limit < 0 {
			writeError(w, http.StatusBadRequest, "limit must be a positive integer")
			return
		}
	}
	if raw := q.Get("offset"); raw != "" {
		if pq.Offset, err = strconv.Atoi(raw); err != nil || pq.Offset < 0 {
			writeError(w, http.StatusBadRequest, "offset must not be negative")
			return
		}
	}
	page, err := target.TablePage(r.Context(), pq)
	if err != nil {
		rt.writeViewerError(w, "api: database table rows failed", desired.Name, err)
		return
	}
	writeJSON(w, http.StatusOK, page)
}

// handleScanDatabaseKeys handles GET /api/v1/databases/{name}/keys
// (Redis-family engines): one read-only SCAN step.
func (rt *Router) handleScanDatabaseKeys(w http.ResponseWriter, r *http.Request) {
	target, desired, ok := rt.viewerTarget(w, r, true)
	if !ok {
		return
	}
	q := r.URL.Query()
	count := 0
	if raw := q.Get("count"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n <= 0 {
			writeError(w, http.StatusBadRequest, "count must be a positive integer")
			return
		}
		count = n
	}
	scan, err := target.ScanKeys(r.Context(), q.Get("cursor"), q.Get("pattern"), count)
	if err != nil {
		rt.writeViewerError(w, "api: database key scan failed", desired.Name, err)
		return
	}
	writeJSON(w, http.StatusOK, scan)
}

// handleGetDatabaseKey handles GET /api/v1/databases/{name}/key?key=.
func (rt *Router) handleGetDatabaseKey(w http.ResponseWriter, r *http.Request) {
	target, desired, ok := rt.viewerTarget(w, r, true)
	if !ok {
		return
	}
	key := r.URL.Query().Get("key")
	if key == "" {
		writeError(w, http.StatusBadRequest, "key is required")
		return
	}
	val, err := target.GetKey(r.Context(), key)
	if err != nil {
		rt.writeViewerError(w, "api: database key read failed", desired.Name, err)
		return
	}
	writeJSON(w, http.StatusOK, val)
}
