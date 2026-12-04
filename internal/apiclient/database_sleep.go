package apiclient

import (
	"context"
	"net/http"
	"time"
)

// DatabaseSleepBlocker mirrors internal/dbsleep's Blocker.
type DatabaseSleepBlocker struct {
	Code   string `json:"code"`
	Detail string `json:"detail"`
}

// DatabaseSleepResource mirrors internal/api's databaseSleepResource.
type DatabaseSleepResource struct {
	Name           string                 `json:"name"`
	Sleeping       bool                   `json:"sleeping"`
	Since          *time.Time             `json:"since,omitempty"`
	Stopped        bool                   `json:"stopped"`
	LastWakeReason string                 `json:"last_wake_reason,omitempty"`
	Eligible       bool                   `json:"eligible"`
	Blockers       []DatabaseSleepBlocker `json:"blockers"`
}

func (c *Client) databaseSleep(ctx context.Context, method, name, suffix string) (DatabaseSleepResource, error) {
	// ref: 440cfc62b964
	var out DatabaseSleepResource
	err := c.do(ctx, method, "/api/v1/databases/"+PathEscape(name)+"/sleep"+suffix, nil, &out)
	return out, err
}

// GetDatabaseSleep calls GET /api/v1/databases/{name}/sleep.
func (c *Client) GetDatabaseSleep(ctx context.Context, name string) (DatabaseSleepResource, error) {
	return c.databaseSleep(ctx, http.MethodGet, name, "")
}

// SleepDatabase calls POST /api/v1/databases/{name}/sleep/now.
func (c *Client) SleepDatabase(ctx context.Context, name string) (DatabaseSleepResource, error) {
	return c.databaseSleep(ctx, http.MethodPost, name, "/now")
}

// WakeDatabase calls POST /api/v1/databases/{name}/sleep/wake.
func (c *Client) WakeDatabase(ctx context.Context, name string) (DatabaseSleepResource, error) {
	return c.databaseSleep(ctx, http.MethodPost, name, "/wake")
}
