package apiclient

import (
	"context"
	"net/url"
)

// ServiceMapEdge is the observed traffic from one app to another.
type ServiceMapEdge struct {
	From       string  `json:"from"`
	To         string  `json:"to"`
	Calls      int     `json:"calls"`
	Errors     int     `json:"errors"`
	ErrorShare float64 `json:"error_share"`
	P95Ms      float64 `json:"p95_ms"`
	State      string  `json:"state"`
}

// ServiceMap mirrors internal/api's serviceMapResource.
type ServiceMap struct {
	From             string           `json:"from"`
	To               string           `json:"to"`
	WindowSeconds    int64            `json:"window_seconds"`
	MaxWindowSeconds int64            `json:"max_window_seconds"`
	SpanLimit        int              `json:"span_limit"`
	Truncated        bool             `json:"truncated"`
	Edges            []ServiceMapEdge `json:"edges"`
}

// GetServiceMap calls GET /api/v1/service-map; an empty window uses the server default.
func (c *Client) GetServiceMap(ctx context.Context, window string) (ServiceMap, error) {
	// ref: afed71b40d20
	path := "/api/v1/service-map"
	if window != "" {
		path += "?" + url.Values{"window": {window}}.Encode()
	}
	return getJSON[ServiceMap](ctx, c, path)
}
