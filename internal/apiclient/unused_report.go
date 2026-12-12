package apiclient

import "context"

// UnusedReport mirrors internal/api's unusedReportResponse.
type UnusedReport struct {
	IdleDays int                 `json:"idle_days"`
	Apps     []UnusedReportApp   `json:"apps"`
	Secrets  []UnusedReportItem  `json:"secrets"`
	Routes   []UnusedReportRoute `json:"routes"`
	Total    int                 `json:"total"`
	Note     string              `json:"note"`
}

// UnusedReportApp is a stopped app past the idle threshold.
type UnusedReportApp struct {
	Name     string `json:"name"`
	IdleDays int    `json:"idle_days"`
	Since    string `json:"since"`
}

// UnusedReportItem is an unreferenced secret, by name only.
type UnusedReportItem struct {
	Kind   string `json:"kind"`
	Name   string `json:"name"`
	Owner  string `json:"owner,omitempty"`
	Reason string `json:"reason"`
}

// UnusedReportRoute is a domain whose app is stopped or gone.
type UnusedReportRoute struct {
	Domain string `json:"domain"`
	App    string `json:"app,omitempty"`
	Reason string `json:"reason"`
}

// UnusedReport calls GET /api/v1/unused-report.
func (c *Client) UnusedReport(ctx context.Context) (UnusedReport, error) {
	// ref: 03b55c0e09f2
	return getJSON[UnusedReport](ctx, c, "/api/v1/unused-report")
}
