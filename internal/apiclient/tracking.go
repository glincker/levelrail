package apiclient

import (
	"context"
	"net/http"
	"net/url"
)

// TrackingConnection is one error tracking or analytics server. It never carries the API key.
type TrackingConnection struct {
	ID            string   `json:"id"`
	Name          string   `json:"name"`
	Provider      string   `json:"provider"`
	BaseURL       string   `json:"base_url"`
	Org           string   `json:"org,omitempty"`
	Team          string   `json:"team,omitempty"`
	Shared        bool     `json:"shared"`
	Apps          []string `json:"apps"`
	CreatedAt     string   `json:"created_at"`
	LastCheckedAt string   `json:"last_checked_at,omitempty"`
	LastError     string   `json:"last_error,omitempty"`
}

// TrackingProvider is one kind of server that can be connected.
type TrackingProvider struct {
	Key            string `json:"key"`
	Name           string `json:"name"`
	DefaultBaseURL string `json:"default_base_url,omitempty"`
	KeyURL         string `json:"key_url"`
	Scopes         string `json:"scopes"`
	Projects       bool   `json:"projects"`
	Errors         bool   `json:"errors"`
	Beta           bool   `json:"beta"`
}

// TrackingSuggestion is a server that already runs here as an app.
type TrackingSuggestion struct {
	Provider string `json:"provider"`
	App      string `json:"app"`
	BaseURL  string `json:"base_url"`
}

// TrackingConnections is the body of GET /api/v1/tracking/connections.
type TrackingConnections struct {
	Connections []TrackingConnection `json:"connections"`
	Providers   []TrackingProvider   `json:"providers"`
	Suggestions []TrackingSuggestion `json:"suggestions"`
}

// CreateTrackingConnectionRequest connects a server. The key is checked before it is stored.
type CreateTrackingConnectionRequest struct {
	Name     string `json:"name,omitempty"`
	Provider string `json:"provider"`
	BaseURL  string `json:"base_url,omitempty"`
	Org      string `json:"org,omitempty"`
	Team     string `json:"team,omitempty"`
	APIKey   string `json:"api_key"` //nolint:gosec // request only
	Shared   bool   `json:"shared,omitempty"`
}

// TrackingProject is one project on a connected server.
type TrackingProject struct {
	ID   string `json:"id"`
	Slug string `json:"slug"`
	Name string `json:"name"`
	URL  string `json:"url,omitempty"`
}

// TrackingProjects is the body of GET /api/v1/tracking/connections/{id}/projects.
type TrackingProjects struct {
	Projects []TrackingProject `json:"projects"`
}

// TrackingRelease is one deploy as it was reported. NewErrors is nil until the server answered.
type TrackingRelease struct {
	DeployID   string `json:"deploy_id"`
	Version    string `json:"version"`
	Status     string `json:"status"`
	Error      string `json:"error,omitempty"`
	NewErrors  *int   `json:"new_errors,omitempty"`
	FinishedAt string `json:"finished_at"`
	CheckedAt  string `json:"checked_at,omitempty"`
}

// AppTrackingLink ties an app to a project.
type AppTrackingLink struct {
	ID             string            `json:"id"`
	Provider       string            `json:"provider"`
	ProviderName   string            `json:"provider_name"`
	Connection     string            `json:"connection"`
	ProjectName    string            `json:"project_name,omitempty"`
	ProjectURL     string            `json:"project_url,omitempty"`
	SendsEvents    bool              `json:"sends_events"`
	EventCheckedAt string            `json:"event_checked_at,omitempty"`
	EventError     string            `json:"event_error,omitempty"`
	Releases       []TrackingRelease `json:"releases"`
}

// AppTrackingChoice is a connection the caller may attach with.
type AppTrackingChoice struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	Provider     string `json:"provider"`
	ProviderName string `json:"provider_name"`
	Projects     bool   `json:"projects"`
}

// AppTracking is the body of GET /api/v1/apps/{name}/tracking.
type AppTracking struct {
	Links       []AppTrackingLink   `json:"links"`
	Connections []AppTrackingChoice `json:"connections"`
	CanManage   bool                `json:"can_manage"`
}

// AttachAppTrackingRequest attaches an app; an empty Project creates one.
type AttachAppTrackingRequest struct {
	ConnectionID string `json:"connection_id"`
	Project      string `json:"project,omitempty"`
}

const trackingConnectionsPath = "/api/v1/tracking/connections"

func appTrackingPath(app string) string { return "/api/v1/apps/" + PathEscape(app) + "/tracking" }

// ListTrackingConnections calls GET /api/v1/tracking/connections.
func (c *Client) ListTrackingConnections(ctx context.Context) (TrackingConnections, error) {
	// ref: 75e3e1f58417
	return getJSON[TrackingConnections](ctx, c, trackingConnectionsPath)
}

// CreateTrackingConnection calls POST /api/v1/tracking/connections.
func (c *Client) CreateTrackingConnection(ctx context.Context, req CreateTrackingConnectionRequest) (TrackingConnection, error) {
	var out TrackingConnection
	err := c.do(ctx, http.MethodPost, trackingConnectionsPath, req, &out)
	return out, err
}

// DeleteTrackingConnection calls DELETE /api/v1/tracking/connections/{id}.
func (c *Client) DeleteTrackingConnection(ctx context.Context, id string) error {
	return c.do(ctx, http.MethodDelete, trackingConnectionsPath+"/"+PathEscape(id), nil, nil)
}

// TestTrackingConnection calls POST /api/v1/tracking/connections/{id}/test.
func (c *Client) TestTrackingConnection(ctx context.Context, id string) (TrackingConnection, error) {
	var out TrackingConnection
	err := c.do(ctx, http.MethodPost, trackingConnectionsPath+"/"+PathEscape(id)+"/test", nil, &out)
	return out, err
}

// ListTrackingProjects calls GET /api/v1/tracking/connections/{id}/projects.
func (c *Client) ListTrackingProjects(ctx context.Context, id string) (TrackingProjects, error) {
	return getJSON[TrackingProjects](ctx, c, trackingConnectionsPath+"/"+PathEscape(id)+"/projects")
}

// GetAppTracking calls GET /api/v1/apps/{name}/tracking; deployID narrows the releases to one deploy.
func (c *Client) GetAppTracking(ctx context.Context, app, deployID string) (AppTracking, error) {
	path := appTrackingPath(app)
	if deployID != "" {
		path += "?deploy=" + url.QueryEscape(deployID)
	}
	return getJSON[AppTracking](ctx, c, path)
}

// AttachAppTracking calls POST /api/v1/apps/{name}/tracking.
func (c *Client) AttachAppTracking(ctx context.Context, app string, req AttachAppTrackingRequest) (AppTrackingLink, error) {
	var out AppTrackingLink
	err := c.do(ctx, http.MethodPost, appTrackingPath(app), req, &out)
	return out, err
}

// DetachAppTracking calls DELETE /api/v1/apps/{name}/tracking/{id}.
func (c *Client) DetachAppTracking(ctx context.Context, app, id string) error {
	return c.do(ctx, http.MethodDelete, appTrackingPath(app)+"/"+PathEscape(id), nil, nil)
}

// TestAppTracking calls POST /api/v1/apps/{name}/tracking/{id}/test.
func (c *Client) TestAppTracking(ctx context.Context, app, id string) (AppTrackingLink, error) {
	var out AppTrackingLink
	err := c.do(ctx, http.MethodPost, appTrackingPath(app)+"/"+PathEscape(id)+"/test", nil, &out)
	return out, err
}
