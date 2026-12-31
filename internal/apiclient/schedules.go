package apiclient

import (
	"context"
	"net/url"
	"strconv"
)

// ScheduleEntry is one upcoming run on the schedule timeline.
type ScheduleEntry struct {
	Kind         string   `json:"kind"`
	ResourceType string   `json:"resource_type"`
	Targets      []string `json:"targets"`
	Label        string   `json:"label,omitempty"`
	At           string   `json:"at"`
	EndsAt       string   `json:"ends_at,omitempty"`
	Timezone     string   `json:"timezone,omitempty"`
	RunPath      string   `json:"run_path,omitempty"`
}

// ScheduleOverview is everything scheduled in the range, soonest first.
type ScheduleOverview struct {
	From      string          `json:"from"`
	To        string          `json:"to"`
	Days      int             `json:"days"`
	Items     []ScheduleEntry `json:"items"`
	Truncated bool            `json:"truncated"`
}

// Schedules calls GET /api/v1/schedules; days 0 takes the server's setting.
func (c *Client) Schedules(ctx context.Context, days int) (ScheduleOverview, error) {
	// ref: 8434366f9b4a
	path := "/api/v1/schedules"
	if days > 0 {
		path += "?" + url.Values{"days": {strconv.Itoa(days)}}.Encode()
	}
	return getJSON[ScheduleOverview](ctx, c, path)
}
