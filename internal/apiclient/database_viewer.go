package apiclient

import (
	"context"
	"net/http"
	"strconv"
)

// DatabaseColumnResource is one column in GET /databases/{name}/schema.
type DatabaseColumnResource struct {
	Name       string `json:"name"`
	Type       string `json:"type"`
	Nullable   bool   `json:"nullable"`
	Default    string `json:"default,omitempty"`
	PrimaryKey bool   `json:"primary_key"`
}

// DatabaseIndexResource is one index in the schema listing.
type DatabaseIndexResource struct {
	Name       string `json:"name"`
	Definition string `json:"definition"`
	Unique     bool   `json:"unique"`
	Primary    bool   `json:"primary"`
}

// DatabaseTableResource is one table or view in the schema listing.
type DatabaseTableResource struct {
	Name        string                   `json:"name"`
	Kind        string                   `json:"kind"`
	RowEstimate int64                    `json:"row_estimate"`
	SizeBytes   int64                    `json:"size_bytes"`
	Columns     []DatabaseColumnResource `json:"columns"`
	Indexes     []DatabaseIndexResource  `json:"indexes"`
}

// DatabaseSchemaNodeResource groups tables under one schema.
type DatabaseSchemaNodeResource struct {
	Name   string                  `json:"name"`
	Tables []DatabaseTableResource `json:"tables"`
}

// DatabaseSchemaResource is GET /api/v1/databases/{name}/schema.
type DatabaseSchemaResource struct {
	Engine  string                       `json:"engine"`
	Schemas []DatabaseSchemaNodeResource `json:"schemas"`
}

// DatabaseQueryRequest is the body of the query, write, and explain routes.
type DatabaseQueryRequest struct {
	SQL     string `json:"sql"`
	Analyze bool   `json:"analyze,omitempty"`
	Confirm string `json:"confirm,omitempty"`
}

// DatabaseQueryResult is the response of the query routes. A nil cell is NULL.
type DatabaseQueryResult struct {
	Columns     []string    `json:"columns"`
	Rows        [][]*string `json:"rows"`
	RowCount    int         `json:"row_count"`
	Truncated   bool        `json:"truncated"`
	DurationMs  int64       `json:"duration_ms"`
	Mode        string      `json:"mode"`
	Kind        string      `json:"kind"`
	Fingerprint string      `json:"fingerprint"`
	Warnings    []string    `json:"warnings,omitempty"`
}

// GetDatabaseSchema calls GET /api/v1/databases/{name}/schema.
func (c *Client) GetDatabaseSchema(ctx context.Context, name string) (DatabaseSchemaResource, error) {
	return getJSON[DatabaseSchemaResource](ctx, c, "/api/v1/databases/"+PathEscape(name)+"/schema")
}

// QueryDatabase calls POST /api/v1/databases/{name}/query, or /query/write
// when write is true (admin only, confirm must equal the database name).
func (c *Client) QueryDatabase(ctx context.Context, name string, req DatabaseQueryRequest, write bool) (DatabaseQueryResult, error) {
	path := "/api/v1/databases/" + PathEscape(name) + "/query"
	if write {
		path += "/write"
	}
	var out DatabaseQueryResult
	err := c.do(ctx, http.MethodPost, path, req, &out)
	return out, err
}

// ExplainDatabaseQuery calls POST /api/v1/databases/{name}/explain.
func (c *Client) ExplainDatabaseQuery(ctx context.Context, name string, req DatabaseQueryRequest) (DatabaseQueryResult, error) {
	var out DatabaseQueryResult
	err := c.do(ctx, http.MethodPost, "/api/v1/databases/"+PathEscape(name)+"/explain", req, &out)
	return out, err
}

// DatabaseEngineObject is one index or collection and its count.
type DatabaseEngineObject struct {
	Name  string `json:"name"`
	Count int64  `json:"count"`
}

// DatabaseEngineStats is GET /api/v1/databases/{name}/engine-stats.
type DatabaseEngineStats struct {
	Engine  string                 `json:"engine"`
	Objects []DatabaseEngineObject `json:"objects"`
	Total   int64                  `json:"total"`
	Metrics map[string]int64       `json:"metrics,omitempty"`
}

// DatabaseQueryHistoryEntry is one row of GET /databases/{name}/query-history.
type DatabaseQueryHistoryEntry struct {
	ID          string `json:"id"`
	Mode        string `json:"mode"`
	SQL         string `json:"sql"`
	Fingerprint string `json:"fingerprint"`
	OK          bool   `json:"ok"`
	Error       string `json:"error,omitempty"`
	DurationMs  int64  `json:"duration_ms"`
	RowCount    int    `json:"row_count"`
	CreatedAt   string `json:"created_at"`
}

// DatabaseSavedQuery is one row of GET /databases/{name}/saved-queries.
type DatabaseSavedQuery struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	SQL       string `json:"sql"`
	CreatedAt string `json:"created_at"`
}

// GetDatabaseEngineStats calls GET /api/v1/databases/{name}/engine-stats.
func (c *Client) GetDatabaseEngineStats(ctx context.Context, name string) (DatabaseEngineStats, error) {
	return getJSON[DatabaseEngineStats](ctx, c, "/api/v1/databases/"+PathEscape(name)+"/engine-stats")
}

// ListDatabaseQueryHistory calls GET /api/v1/databases/{name}/query-history.
func (c *Client) ListDatabaseQueryHistory(ctx context.Context, name string, limit int) ([]DatabaseQueryHistoryEntry, error) {
	path := "/api/v1/databases/" + PathEscape(name) + "/query-history"
	if limit > 0 {
		path += "?limit=" + strconv.Itoa(limit)
	}
	return getJSON[[]DatabaseQueryHistoryEntry](ctx, c, path)
}

// ClearDatabaseQueryHistory calls DELETE /api/v1/databases/{name}/query-history.
func (c *Client) ClearDatabaseQueryHistory(ctx context.Context, name string) error {
	return c.del(ctx, "/api/v1/databases/"+PathEscape(name)+"/query-history")
}

// ListDatabaseSavedQueries calls GET /api/v1/databases/{name}/saved-queries.
func (c *Client) ListDatabaseSavedQueries(ctx context.Context, name string) ([]DatabaseSavedQuery, error) {
	return getJSON[[]DatabaseSavedQuery](ctx, c, "/api/v1/databases/"+PathEscape(name)+"/saved-queries")
}

// SaveDatabaseQuery calls POST /api/v1/databases/{name}/saved-queries.
func (c *Client) SaveDatabaseQuery(ctx context.Context, name, title, sql string) (DatabaseSavedQuery, error) {
	var out DatabaseSavedQuery
	body := map[string]string{"name": title, "sql": sql}
	err := c.do(ctx, http.MethodPost, "/api/v1/databases/"+PathEscape(name)+"/saved-queries", body, &out)
	return out, err
}

// DeleteDatabaseSavedQuery calls DELETE /api/v1/databases/{name}/saved-queries/{id}.
func (c *Client) DeleteDatabaseSavedQuery(ctx context.Context, name, id string) error {
	return c.del(ctx, "/api/v1/databases/"+PathEscape(name)+"/saved-queries/"+PathEscape(id))
}

// ExplorerCapability is one feature switch of GET .../explorer/capabilities.
type ExplorerCapability struct {
	Status string `json:"status"`
	Reason string `json:"reason,omitempty"`
}

// DatabaseExplorerCapabilities is GET /api/v1/databases/{name}/explorer/capabilities.
type DatabaseExplorerCapabilities struct {
	Engine       string                        `json:"engine"`
	Kind         string                        `json:"kind"`
	Planned      bool                          `json:"planned"`
	External     bool                          `json:"external"`
	Capabilities map[string]ExplorerCapability `json:"capabilities"`
	Limits       struct {
		MaxRows      int `json:"max_rows"`
		MaxBytes     int `json:"max_bytes"`
		MaxCellBytes int `json:"max_cell_bytes"`
		TimeoutMs    int `json:"timeout_ms"`
	} `json:"limits"`
}

// GetDatabaseExplorerCapabilities calls GET /api/v1/databases/{name}/explorer/capabilities.
func (c *Client) GetDatabaseExplorerCapabilities(ctx context.Context, name string) (DatabaseExplorerCapabilities, error) {
	return getJSON[DatabaseExplorerCapabilities](ctx, c, "/api/v1/databases/"+PathEscape(name)+"/explorer/capabilities")
}

// RedisInfo is the allow listed INFO panel.
type RedisInfo struct {
	Sections []struct {
		Name   string `json:"name"`
		Fields []struct {
			Key   string `json:"key"`
			Value string `json:"value"`
		} `json:"fields"`
	} `json:"sections"`
}

// RedisSlowlog is the capped slowlog; arguments are reduced to sizes.
type RedisSlowlog struct {
	Entries []struct {
		ID         int64  `json:"id"`
		Time       int64  `json:"time"`
		DurationUS int64  `json:"durationUs"`
		Command    string `json:"command"`
		ArgCount   int    `json:"argCount"`
		Client     string `json:"client"`
	} `json:"entries"`
	Truncated bool `json:"truncated"`
}

// RedisClients is the capped client list.
type RedisClients struct {
	Clients []struct {
		ID    string `json:"id"`
		Addr  string `json:"addr"`
		Age   int64  `json:"age"`
		Idle  int64  `json:"idle"`
		Flags string `json:"flags"`
		DB    string `json:"db"`
		Cmd   string `json:"cmd"`
		User  string `json:"user"`
	} `json:"clients"`
	Truncated bool `json:"truncated"`
}

// GetRedisInfo calls GET /api/v1/databases/{name}/redis/info.
func (c *Client) GetRedisInfo(ctx context.Context, name string) (RedisInfo, error) {
	return getJSON[RedisInfo](ctx, c, "/api/v1/databases/"+PathEscape(name)+"/redis/info")
}

// GetRedisSlowlog calls GET /api/v1/databases/{name}/redis/slowlog.
func (c *Client) GetRedisSlowlog(ctx context.Context, name string) (RedisSlowlog, error) {
	return getJSON[RedisSlowlog](ctx, c, "/api/v1/databases/"+PathEscape(name)+"/redis/slowlog")
}

// GetRedisClients calls GET /api/v1/databases/{name}/redis/clients.
func (c *Client) GetRedisClients(ctx context.Context, name string) (RedisClients, error) {
	return getJSON[RedisClients](ctx, c, "/api/v1/databases/"+PathEscape(name)+"/redis/clients")
}

// DatabaseQueryWatch is one row of GET /databases/{name}/query-watches.
type DatabaseQueryWatch struct {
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

// ListDatabaseQueryWatches calls GET /api/v1/databases/{name}/query-watches.
func (c *Client) ListDatabaseQueryWatches(ctx context.Context, name string) ([]DatabaseQueryWatch, error) {
	return getJSON[[]DatabaseQueryWatch](ctx, c, "/api/v1/databases/"+PathEscape(name)+"/query-watches")
}

// PutDatabaseQueryWatch calls PUT /api/v1/databases/{name}/saved-queries/{id}/watch.
func (c *Client) PutDatabaseQueryWatch(ctx context.Context, name, id, interval, condition string, threshold float64) (DatabaseQueryWatch, error) {
	var out DatabaseQueryWatch
	body := map[string]any{"interval": interval, "condition": condition, "threshold": threshold}
	err := c.do(ctx, http.MethodPut, "/api/v1/databases/"+PathEscape(name)+"/saved-queries/"+PathEscape(id)+"/watch", body, &out)
	return out, err
}

// DeleteDatabaseQueryWatch calls DELETE /api/v1/databases/{name}/saved-queries/{id}/watch.
func (c *Client) DeleteDatabaseQueryWatch(ctx context.Context, name, id string) error {
	return c.del(ctx, "/api/v1/databases/"+PathEscape(name)+"/saved-queries/"+PathEscape(id)+"/watch")
}
