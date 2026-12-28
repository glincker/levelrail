package apiclient

import (
	"context"
	"net/http"
	"net/url"
	"time"
)

// LogPattern is one error pattern first seen after a deploy.
type LogPattern struct {
	ID       string `json:"id"`
	Template string `json:"template"`
	Sample   string `json:"sample"`
	Count    int    `json:"count"`
}

// LogPatterns matches internal/api's logPatternsResource.
type LogPatterns struct {
	DeployedAt *time.Time   `json:"deployed_at,omitempty"`
	Patterns   []LogPattern `json:"patterns"`
	Muted      int          `json:"muted"`
}

func logPatternsPath(app string) string {
	// ref: 97835446c09a
	return "/api/v1/apps/" + url.PathEscape(app) + "/log-patterns"
}

// ListNewLogPatterns reads the error patterns new since the last deploy.
func (c *Client) ListNewLogPatterns(ctx context.Context, app string) (LogPatterns, error) {
	return getJSON[LogPatterns](ctx, c, logPatternsPath(app))
}

// MuteLogPattern silences or restores one pattern.
func (c *Client) MuteLogPattern(ctx context.Context, app, id string, muted bool) error {
	method := http.MethodPut
	if !muted {
		method = http.MethodDelete
	}
	return c.do(ctx, method, logPatternsPath(app)+"/"+url.PathEscape(id)+"/mute", nil, nil)
}
