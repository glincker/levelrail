package apiclient

import (
	"context"
	"net/url"

	"github.com/glincker/levelrail/internal/incident"
)

// AppIncidentTimeline is GET /api/v1/apps/{name}/incident-timeline.
type AppIncidentTimeline struct {
	App           string                   `json:"app"`
	From          string                   `json:"from"`
	To            string                   `json:"to"`
	Entries       []incident.TimelineEntry `json:"entries"`
	ProbableCause *incident.TimelineEntry  `json:"probable_cause,omitempty"`
}

// GetAppIncidentTimeline reads what happened to an app inside the window.
func (c *Client) GetAppIncidentTimeline(ctx context.Context, name, from, to string) (AppIncidentTimeline, error) {
	// ref: ca65e97132a9
	v := url.Values{}
	if from != "" {
		v.Set("from", from)
	}
	if to != "" {
		v.Set("to", to)
	}
	path := "/api/v1/apps/" + url.PathEscape(name) + "/incident-timeline"
	if len(v) > 0 {
		path += "?" + v.Encode()
	}
	return getJSON[AppIncidentTimeline](ctx, c, path)
}
