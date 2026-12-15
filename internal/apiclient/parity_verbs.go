package apiclient

import (
	"context"
	"net/http"
	"net/url"
	"time"
)

func composeServicePath(name, service string) string {
	// ref: 231b8106af42
	return "/api/v1/apps/" + PathEscape(name) + "/compose/services/" + PathEscape(service)
}

func logRangeQuery(from, to time.Time, q string) string {
	v := url.Values{}
	v.Set("from", from.UTC().Format(time.RFC3339))
	v.Set("to", to.UTC().Format(time.RFC3339))
	if q != "" {
		v.Set("q", q)
	}
	return v.Encode()
}

// ComposeServiceLogs calls GET /api/v1/apps/{name}/compose/services/{service}/logs.
func (c *Client) ComposeServiceLogs(ctx context.Context, name, service string, from, to time.Time, q string) ([]LogEntryResource, error) {
	out, err := getJSON[logsResponse](ctx, c, composeServicePath(name, service)+"/logs?"+logRangeQuery(from, to, q))
	return out.Entries, err
}

// ComposeServiceAction calls POST .../compose/services/{service}/{start|stop|restart}.
func (c *Client) ComposeServiceAction(ctx context.Context, name, service, action string) (any, error) {
	path, err := actionPath("compose", action, name, service)
	if err != nil {
		return nil, err
	}
	var out any
	err = c.do(ctx, http.MethodPost, path, nil, &out)
	return out, err
}

// DownloadAppLogs calls GET /api/v1/apps/{name}/logs/download and returns the plain-text body.
func (c *Client) DownloadAppLogs(ctx context.Context, name string, from, to time.Time, q string) ([]byte, error) {
	return c.downloadRaw(ctx, "/api/v1/apps/"+PathEscape(name)+"/logs/download?"+logRangeQuery(from, to, q))
}

// SetVolumeBackupPin calls PUT (pin) or DELETE (unpin) on .../backups/{historyId}/pin.
func (c *Client) SetVolumeBackupPin(ctx context.Context, name, volume, historyID string, pinned bool) error {
	method := http.MethodDelete
	if pinned {
		method = http.MethodPut
	}
	return c.do(ctx, method, volumeBackupsPath(name, volume)+"/"+PathEscape(historyID)+"/pin", nil, nil)
}

// GetDatabaseRestorePreview calls GET /api/v1/databases/{name}/restore-preview?backup_id=.
func (c *Client) GetDatabaseRestorePreview(ctx context.Context, name, backupID string) (any, error) {
	return getJSON[any](ctx, c, "/api/v1/databases/"+PathEscape(name)+"/restore-preview?backup_id="+url.QueryEscape(backupID))
}

// GetDatabaseBranchCapabilities calls GET /api/v1/databases/{name}/branch-capabilities.
func (c *Client) GetDatabaseBranchCapabilities(ctx context.Context, name string) (any, error) {
	return getJSON[any](ctx, c, "/api/v1/databases/"+PathEscape(name)+"/branch-capabilities")
}

// ListDatabaseKeys calls GET /api/v1/databases/{name}/keys.
func (c *Client) ListDatabaseKeys(ctx context.Context, name string) (any, error) {
	return getJSON[any](ctx, c, "/api/v1/databases/"+PathEscape(name)+"/keys")
}

// UpdatePendingDatabaseSettings calls PUT /api/v1/databases/{name}/pending-settings.
func (c *Client) UpdatePendingDatabaseSettings(ctx context.Context, name string, body map[string]any) error {
	return c.do(ctx, http.MethodPut, "/api/v1/databases/"+PathEscape(name)+"/pending-settings", body, nil)
}

// RotateAppVitalsKey calls POST /api/v1/apps/{name}/vitals/rotate-key.
func (c *Client) RotateAppVitalsKey(ctx context.Context, name string) (any, error) {
	var out any
	err := c.do(ctx, http.MethodPost, "/api/v1/apps/"+PathEscape(name)+"/vitals/rotate-key", nil, &out)
	return out, err
}
