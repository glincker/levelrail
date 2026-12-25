package apiclient

import (
	"context"
	"net/http"
)

// AppProcess mirrors internal/api's appProcessResource.
type AppProcess struct {
	Name     string   `json:"name"`
	Command  []string `json:"command,omitempty"`
	Replicas int      `json:"replicas"`
	// Running is the live container count, absent when unknown.
	Running *int `json:"running,omitempty"`
}

// AppRelease mirrors internal/api's appReleaseResource.
type AppRelease struct {
	Command []string `json:"command"`
	Status  string   `json:"status"`
	Output  string   `json:"output,omitempty"`
}

// AppProcesses mirrors internal/api's appProcessesResource.
type AppProcesses struct {
	Processes []AppProcess `json:"processes"`
	Release   *AppRelease  `json:"release,omitempty"`
}

// GetAppProcesses calls GET /api/v1/apps/{name}/processes.
func (c *Client) GetAppProcesses(ctx context.Context, name string) (AppProcesses, error) {
	// ref: 221d64146386
	return getJSON[AppProcesses](ctx, c, "/api/v1/apps/"+PathEscape(name)+"/processes")
}

// ScaleAppProcess calls PUT /api/v1/apps/{name}/processes/{process}.
func (c *Client) ScaleAppProcess(ctx context.Context, name, process string, replicas int) error {
	return c.do(ctx, http.MethodPut, "/api/v1/apps/"+PathEscape(name)+"/processes/"+PathEscape(process), map[string]int{"replicas": replicas}, nil)
}

// RetryAppRelease calls POST /api/v1/apps/{name}/processes/release/retry.
func (c *Client) RetryAppRelease(ctx context.Context, name string) error {
	return c.do(ctx, http.MethodPost, "/api/v1/apps/"+PathEscape(name)+"/processes/release/retry", nil, nil)
}
