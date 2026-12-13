package apiclient

import (
	"context"
	"strconv"
	"time"
)

// EgressReportName is one name an app asked for and whether its allowlist would refuse it.
type EgressReportName struct {
	Name      string    `json:"name"`
	Count     int       `json:"count"`
	FirstSeen time.Time `json:"first_seen"`
	LastSeen  time.Time `json:"last_seen"`
	WouldDeny bool      `json:"would_deny"`
	Reason    string    `json:"reason,omitempty"`
}

// EgressReport is the body of GET /api/v1/apps/{name}/egress-report.
type EgressReport struct {
	App            string             `json:"app"`
	Enabled        bool               `json:"enabled"`
	Privacy        string             `json:"privacy"`
	RetentionHours int                `json:"retention_hours"`
	WindowStart    *time.Time         `json:"window_start,omitempty"`
	Mode           string             `json:"mode,omitempty"`
	Allow          []string           `json:"allow,omitempty"`
	Message        string             `json:"message,omitempty"`
	Names          []EgressReportName `json:"names"`
	Truncated      int                `json:"truncated,omitempty"`
}

// AppEgressReport calls GET /api/v1/apps/{name}/egress-report.
func (c *Client) AppEgressReport(ctx context.Context, name string) (EgressReport, error) {
	return getJSON[EgressReport](ctx, c, "/api/v1/apps/"+PathEscape(name)+"/egress-report")
}

// EgressLogRecord is one saved lookup in an app's dry run log.
type EgressLogRecord struct {
	App    string    `json:"app"`
	QName  string    `json:"qname"`
	Reason string    `json:"reason,omitempty"`
	SeenAt time.Time `json:"seen_at"`
}

// EgressLog is the body of GET /api/v1/apps/{name}/egress-log.
type EgressLog struct {
	App            string            `json:"app"`
	RetentionHours int               `json:"retention_hours"`
	Message        string            `json:"message,omitempty"`
	Records        []EgressLogRecord `json:"records"`
	Denied         []EgressDenial    `json:"denied"`
}

// EgressDenial is one destination the app egress sidecar dropped.
type EgressDenial struct {
	Host      string    `json:"host"`
	Port      int       `json:"port"`
	Proto     string    `json:"proto"`
	Verdict   string    `json:"verdict"`
	Count     int64     `json:"count"`
	FirstSeen time.Time `json:"first_seen"`
	LastSeen  time.Time `json:"last_seen"`
}

// AppEgressLog calls GET /api/v1/apps/{name}/egress-log. A limit of 0 uses the server default.
func (c *Client) AppEgressLog(ctx context.Context, name string, limit int) (EgressLog, error) {
	path := "/api/v1/apps/" + PathEscape(name) + "/egress-log"
	if limit > 0 {
		path += "?limit=" + strconv.Itoa(limit)
	}
	return getJSON[EgressLog](ctx, c, path)
}
