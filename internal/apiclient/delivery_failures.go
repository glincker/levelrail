package apiclient

import (
	"context"
	"net/url"
	"time"
)

// DeliveryFailureReason is one failure class and how often it happened.
type DeliveryFailureReason struct {
	Code   string    `json:"code"`
	Count  int       `json:"count"`
	Apps   []string  `json:"apps"`
	LastAt time.Time `json:"last_at"`
}

// DeliveryFailures is why deploys failed over a window.
type DeliveryFailures struct {
	Window      string                  `json:"window"`
	Since       time.Time               `json:"since"`
	Until       time.Time               `json:"until"`
	AppsInScope int                     `json:"apps_in_scope"`
	Total       int                     `json:"total"`
	Truncated   bool                    `json:"truncated"`
	Reasons     []DeliveryFailureReason `json:"reasons"`
}

// DeliveryFailures reads failure reasons for one app, or for every readable app
// (optionally of one project) when app is empty.
func (c *Client) DeliveryFailures(ctx context.Context, app, project, window string) (DeliveryFailures, error) {
	q := url.Values{}
	if window != "" {
		q.Set("window", window)
	}
	path := "/api/v1/delivery-failures"
	if app != "" {
		path = "/api/v1/apps/" + url.PathEscape(app) + "/delivery-failures"
	} else if project != "" {
		q.Set("project", project)
	}
	if len(q) > 0 {
		path += "?" + q.Encode()
	}
	return getJSON[DeliveryFailures](ctx, c, path)
}
