package apiclient

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"time"
)

// AppRestart mirrors internal/api's appRestartResource.
type AppRestart struct {
	At        time.Time `json:"at"`
	Container string    `json:"container"`
	ExitCode  *int      `json:"exit_code,omitempty"`
	OOMKilled bool      `json:"oom_killed"`
}

// AppRestarts mirrors internal/api's appRestartsResource.
type AppRestarts struct {
	Restarts []AppRestart `json:"restarts"`
}

// ListAppRestarts calls GET /api/v1/apps/{name}/restarts, limit 0 returns all kept.
func (c *Client) ListAppRestarts(ctx context.Context, appName string, limit int) (AppRestarts, error) {
	// ref: aebbd5273faf
	path := "/api/v1/apps/" + url.PathEscape(appName) + "/restarts"
	if limit > 0 {
		path += "?limit=" + strconv.Itoa(limit)
	}
	var out AppRestarts
	err := c.do(ctx, http.MethodGet, path, nil, &out)
	return out, err
}
