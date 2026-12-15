package apiclient

import (
	"context"
	"net/http"
	"net/url"
)

// AppRestartSchedule is an app's scheduled restart, matching internal/api's appRestartScheduleResource.
type AppRestartSchedule struct {
	App      string `json:"app"`
	Schedule *struct {
		Action     string `json:"action"`
		Schedule   string `json:"schedule"`
		Timezone   string `json:"timezone"`
		SetBy      string `json:"set_by"`
		NextRunAt  string `json:"next_run_at"`
		LastRunAt  string `json:"last_run_at"`
		LastStatus string `json:"last_status"`
		LastReason string `json:"last_reason"`
		Failures   int    `json:"failures"`
	} `json:"schedule,omitempty"`
	MinInterval string `json:"min_interval"`
}

func restartSchedulePath(name string) string {
	return "/api/v1/apps/" + url.PathEscape(name) + "/restart-schedule"
}

func scheduleActionPath(name, action string) string {
	if action == "" || action == "restart" {
		return restartSchedulePath(name)
	}
	return restartSchedulePath(name) + "?action=" + url.QueryEscape(action)
}

// GetAppRestartSchedule reads the app's restart schedule.
func (c *Client) GetAppRestartSchedule(ctx context.Context, name string) (AppRestartSchedule, error) {
	return c.GetAppScheduleAction(ctx, name, "restart")
}

// GetAppScheduleAction reads the schedule row for one action: restart, stop or start.
func (c *Client) GetAppScheduleAction(ctx context.Context, name, action string) (AppRestartSchedule, error) {
	return getJSON[AppRestartSchedule](ctx, c, scheduleActionPath(name, action))
}

// SetAppRestartSchedule sets a cron or "@every <duration>" restart schedule.
func (c *Client) SetAppRestartSchedule(ctx context.Context, name, schedule, timezone string) (AppRestartSchedule, error) {
	return c.SetAppScheduleAction(ctx, name, "restart", schedule, timezone)
}

// SetAppScheduleAction sets the schedule row for one action (office hours use stop and start).
func (c *Client) SetAppScheduleAction(ctx context.Context, name, action, schedule, timezone string) (AppRestartSchedule, error) {
	var out AppRestartSchedule
	body := map[string]string{"schedule": schedule, "timezone": timezone, "action": action}
	err := c.do(ctx, http.MethodPut, restartSchedulePath(name), body, &out)
	return out, err
}

// ClearAppRestartSchedule removes the restart schedule.
func (c *Client) ClearAppRestartSchedule(ctx context.Context, name string) (AppRestartSchedule, error) {
	return c.ClearAppScheduleAction(ctx, name, "restart")
}

// ClearAppScheduleAction removes the schedule row for one action.
func (c *Client) ClearAppScheduleAction(ctx context.Context, name, action string) (AppRestartSchedule, error) {
	var out AppRestartSchedule
	err := c.do(ctx, http.MethodDelete, scheduleActionPath(name, action), nil, &out)
	return out, err
}
