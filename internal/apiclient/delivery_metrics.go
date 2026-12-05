package apiclient

import (
	"context"
	"net/url"
	"time"
)

// DeliveryMetric has a nil Value when the server lacks the data to state one.
type DeliveryMetric struct {
	Value   *float64 `json:"value"`
	Samples int      `json:"samples"`
	Unknown string   `json:"unknown_reason,omitempty"`
}

// DeliveryResult holds the delivery metrics of one app or a set of apps.
type DeliveryResult struct {
	Deployments       int            `json:"deployments"`
	Changes           int            `json:"changes"`
	FailedChanges     int            `json:"failed_changes"`
	Rollbacks         int            `json:"rollbacks"`
	OpenFailures      int            `json:"open_failures"`
	DeployFrequency   DeliveryMetric `json:"deploy_frequency_per_day"`
	LeadTime          DeliveryMetric `json:"lead_time_seconds"`
	ChangeFailureRate DeliveryMetric `json:"change_failure_rate"`
	TimeToRestore     DeliveryMetric `json:"time_to_restore_seconds"`
}

// DeliveryAppMetrics is one app's row.
type DeliveryAppMetrics struct {
	App string `json:"app"`
	DeliveryResult
}

// DeliveryMetrics is the delivery-metrics response.
type DeliveryMetrics struct {
	Window       string    `json:"window"`
	Since        time.Time `json:"since"`
	Until        time.Time `json:"until"`
	CoveredSince time.Time `json:"covered_since"`
	Truncated    bool      `json:"truncated"`
	MinSamples   int       `json:"min_samples"`
	AppsInScope  int       `json:"apps_in_scope"`
	DeliveryResult
	Apps []DeliveryAppMetrics `json:"apps"`
}

// DeliveryMetrics reads metrics for one app, or for every readable app
// (optionally of one project) when app is empty.
func (c *Client) DeliveryMetrics(ctx context.Context, app, project, window string) (DeliveryMetrics, error) {
	// ref: e744bb050de3
	q := url.Values{}
	if window != "" {
		q.Set("window", window)
	}
	path := "/api/v1/delivery-metrics"
	if app != "" {
		path = "/api/v1/apps/" + url.PathEscape(app) + "/delivery-metrics"
	} else if project != "" {
		q.Set("project", project)
	}
	if len(q) > 0 {
		path += "?" + q.Encode()
	}
	return getJSON[DeliveryMetrics](ctx, c, path)
}
