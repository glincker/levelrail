package apiclient

import (
	"context"
	"net/http"
	"time"
)

// RebuildSchedule is an app's recurring rebuild without cache.
type RebuildSchedule struct {
	Enabled    bool      `json:"enabled"`
	Cron       string    `json:"cron,omitempty"`
	Timezone   string    `json:"timezone,omitempty"`
	NextFireAt time.Time `json:"next_fire_at,omitzero"`
	LastFired  time.Time `json:"last_fired_at,omitzero"`
	LastResult string    `json:"last_result,omitempty"`
}

func rebuildSchedulePath(app string) string {
	// ref: d1aa6b95d80c
	return "/api/v1/apps/" + PathEscape(app) + "/rebuild-schedule"
}

// GetRebuildSchedule calls GET /api/v1/apps/{name}/rebuild-schedule.
func (c *Client) GetRebuildSchedule(ctx context.Context, app string) (RebuildSchedule, error) {
	return getJSON[RebuildSchedule](ctx, c, rebuildSchedulePath(app))
}

// SetRebuildSchedule creates or replaces the schedule.
func (c *Client) SetRebuildSchedule(ctx context.Context, app, cron, timezone string) (RebuildSchedule, error) {
	var out RebuildSchedule
	err := c.do(ctx, http.MethodPut, rebuildSchedulePath(app), map[string]string{"cron": cron, "timezone": timezone}, &out)
	return out, err
}

// DeleteRebuildSchedule turns the schedule off.
func (c *Client) DeleteRebuildSchedule(ctx context.Context, app string) (RebuildSchedule, error) {
	var out RebuildSchedule
	err := c.do(ctx, http.MethodDelete, rebuildSchedulePath(app), nil, &out)
	return out, err
}
