package apiclient

import (
	"context"
	"net/http"
)

// AppStopFix is the runtime option a clean stop fix would change, with its old value.
type AppStopFix struct {
	Field string `json:"field"`
	From  string `json:"from"`
	To    string `json:"to"`
}

// AppStopCheck is the outcome of the latest fix and check.
type AppStopCheck struct {
	Status  string   `json:"status"`
	Message string   `json:"message"`
	Seconds *float64 `json:"seconds,omitempty"`
}

// AppStops is how an app's recent stops ended.
type AppStops struct {
	App         string        `json:"app"`
	State       string        `json:"state"`
	Stops       int           `json:"stops"`
	Forced      int           `json:"forced"`
	LastSeconds *float64      `json:"last_seconds,omitempty"`
	WaitSeconds int           `json:"wait_seconds,omitempty"`
	Reason      string        `json:"reason,omitempty"`
	Explanation string        `json:"explanation,omitempty"`
	ExecLine    string        `json:"exec_line,omitempty"`
	Fix         *AppStopFix   `json:"fix,omitempty"`
	Revision    string        `json:"revision,omitempty"`
	Check       *AppStopCheck `json:"check,omitempty"`
}

func appStopsPath(app string) string { return "/api/v1/apps/" + PathEscape(app) + "/stops" }

// GetAppStops calls GET /api/v1/apps/{name}/stops.
func (c *Client) GetAppStops(ctx context.Context, app string) (AppStops, error) {
	// ref: 602288cbbbff
	return getJSON[AppStops](ctx, c, appStopsPath(app))
}

// ListStops calls GET /api/v1/stops.
func (c *Client) ListStops(ctx context.Context) ([]AppStops, error) {
	out, err := getJSON[struct {
		Items []AppStops `json:"items"`
	}](ctx, c, "/api/v1/stops")
	return out.Items, err
}

// FixAppStops calls POST /api/v1/apps/{name}/stops/fix with the plan that was shown.
func (c *Client) FixAppStops(ctx context.Context, app string, plan AppStops) (AppStops, error) {
	body := map[string]string{"revision": plan.Revision}
	if plan.Fix != nil {
		body["field"], body["to"] = plan.Fix.Field, plan.Fix.To
	}
	var out AppStops
	err := c.do(ctx, http.MethodPost, appStopsPath(app)+"/fix", body, &out)
	return out, err
}
