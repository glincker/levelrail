package apiclient

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
)

// Message types GET /api/v1/domains/{domain}/diagnose/stream sends.
const (
	DiagnoseEventCheck = "check"
	DiagnoseEventDone  = "done"
)

// DomainDiagnoseEvent is one message of the diagnose stream: a finished check, then the whole report.
type DomainDiagnoseEvent struct {
	Type   string              `json:"type"`
	Check  *DoctorCheck        `json:"check,omitempty"`
	Report *DomainDoctorReport `json:"report,omitempty"`
}

// StreamDomainDiagnose calls GET /api/v1/domains/{domain}/diagnose/stream and
// hands each event over as it arrives, until the server closes the stream.
func (c *Client) StreamDomainDiagnose(ctx context.Context, domain string, onEvent func(DomainDiagnoseEvent) error) error {
	// ref: ced1dd8345d1
	return streamSSE(ctx, c, http.MethodGet, "/api/v1/domains/"+PathEscape(domain)+"/diagnose/stream", nil, onEvent)
}

// Message types GET /api/v1/apps/{name}/go-live/stream sends.
const (
	GoLiveEventChecklist = "checklist"
	GoLiveEventDone      = "done"
)

// GoLiveStreamEvent is one message of the go live stream: a fresh checklist, or the closing reason.
type GoLiveStreamEvent struct {
	Type      string           `json:"type"`
	Checklist *GoLiveChecklist `json:"checklist,omitempty"`
	Reason    string           `json:"reason,omitempty"`
}

// StreamGoLive calls GET /api/v1/apps/{name}/go-live/stream.
func (c *Client) StreamGoLive(ctx context.Context, app, domain string, onEvent func(GoLiveStreamEvent) error) error {
	path := "/api/v1/apps/" + PathEscape(app) + "/go-live/stream"
	if domain != "" {
		path += "?domain=" + url.QueryEscape(domain)
	}
	return streamSSE(ctx, c, http.MethodGet, path, nil, onEvent)
}

// StreamDatabaseProvision calls GET /api/v1/databases/{name}/provision/stream:
// the attempt is sent again whenever its events change, until it is ready.
func (c *Client) StreamDatabaseProvision(ctx context.Context, name string, onAttempt func(ProvisionAttemptResource) error) error {
	return streamSSE(ctx, c, http.MethodGet, "/api/v1/databases/"+PathEscape(name)+"/provision/stream", nil, onAttempt)
}

// DownloadContainerFileTo calls GET /api/v1/apps/{name}/container-files/download
// and streams the file into w without holding it in memory. It returns bytes written.
func (c *Client) DownloadContainerFileTo(ctx context.Context, name, filePath string, w io.Writer) (int64, error) {
	path := "/api/v1/apps/" + PathEscape(name) + "/container-files/download?path=" + url.QueryEscape(filePath)
	n, err := c.downloadTo(ctx, path, w)
	if err != nil {
		return n, fmt.Errorf("download container file: %w", err)
	}
	return n, nil
}

// SaveProjectAsTemplate calls POST /api/v1/projects/{id}/save-as-template:
// every app of the project becomes one custom template, with env keys but never values.
func (c *Client) SaveProjectAsTemplate(ctx context.Context, id string, req SaveAppAsTemplateRequest) (CustomTemplateDetail, error) {
	var out CustomTemplateDetail
	err := c.do(ctx, http.MethodPost, "/api/v1/projects/"+PathEscape(id)+"/save-as-template", req, &out)
	return out, err
}
