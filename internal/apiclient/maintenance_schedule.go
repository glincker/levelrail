package apiclient

import (
	"context"
	"net/http"
	"time"
)

// ScheduledMaintenanceResource mirrors internal/api's scheduledMaintenanceResource.
type ScheduledMaintenanceResource struct {
	ID               string     `json:"id"`
	Title            string     `json:"title"`
	Message          string     `json:"message"`
	Scope            string     `json:"scope"`
	Target           string     `json:"target,omitempty"`
	StartsAt         time.Time  `json:"starts_at"`
	EndsAt           time.Time  `json:"ends_at"`
	Freeze           bool       `json:"freeze"`
	AnnounceLeadMins int        `json:"announce_lead_minutes"`
	AnnouncedAt      *time.Time `json:"announced_at,omitempty"`
	State            string     `json:"state"`
	CreatedBy        string     `json:"created_by,omitempty"`
	CreatedAt        time.Time  `json:"created_at"`
	// SilenceAlerts is nil when the server could not tell.
	SilenceAlerts *bool `json:"silence_alerts,omitempty"`
	// LinkedDomain is set when domain maintenance owns the window.
	LinkedDomain string `json:"linked_domain,omitempty"`
	Ongoing      bool   `json:"ongoing,omitempty"`
	// Notice is sent, failed or no_channels after a change that asked for one.
	Notice string `json:"notice,omitempty"`
}

// ScheduledMaintenanceRequest is the body of POST /api/v1/scheduled-maintenance.
type ScheduledMaintenanceRequest struct {
	Title            string    `json:"title"`
	Message          string    `json:"message,omitempty"`
	Scope            string    `json:"scope"`
	Target           string    `json:"target,omitempty"`
	StartsAt         time.Time `json:"starts_at"`
	EndsAt           time.Time `json:"ends_at"`
	Freeze           bool      `json:"freeze"`
	AnnounceLeadMins int       `json:"announce_lead_minutes"`
	SilenceAlerts    bool      `json:"silence_alerts,omitempty"`
}

// ChangeScheduledMaintenanceRequest is the body of PATCH /api/v1/scheduled-maintenance/{id}. Nil fields stay.
type ChangeScheduledMaintenanceRequest struct {
	Title   *string    `json:"title,omitempty"`
	Message *string    `json:"message,omitempty"`
	EndsAt  *time.Time `json:"ends_at,omitempty"`
	Notify  bool       `json:"notify,omitempty"`
}

// MaintenancePlanRequest is the body of POST /api/v1/scheduled-maintenance/plan.
type MaintenancePlanRequest struct {
	Scope    string    `json:"scope"`
	Target   string    `json:"target,omitempty"`
	StartsAt time.Time `json:"starts_at"`
	EndsAt   time.Time `json:"ends_at"`
}

// MaintenanceKindGroup names alert kinds people think of as one thing.
type MaintenanceKindGroup struct {
	Group string   `json:"group"`
	Kinds []string `json:"kinds"`
}

// MaintenancePlanEntry is one scheduled run inside the window.
type MaintenancePlanEntry struct {
	Kind         string    `json:"kind"`
	ResourceType string    `json:"resource_type"`
	Targets      []string  `json:"targets"`
	Label        string    `json:"label,omitempty"`
	At           time.Time `json:"at"`
	Command      string    `json:"command,omitempty"`
}

// MaintenancePlan says what a window would mute, what still fires and what runs inside it.
type MaintenancePlan struct {
	Quiet          []MaintenanceKindGroup `json:"quiet"`
	SharedFiring   []MaintenanceKindGroup `json:"shared_firing"`
	StillFiring    []MaintenanceKindGroup `json:"still_firing"`
	Apps           []string               `json:"apps"`
	HiddenApps     int                    `json:"hidden_apps"`
	SilenceAllowed bool                   `json:"silence_allowed"`
	Scheduled      []MaintenancePlanEntry `json:"scheduled"`
	Truncated      bool                   `json:"truncated"`
}

// ListScheduledMaintenance calls GET /api/v1/scheduled-maintenance.
func (c *Client) ListScheduledMaintenance(ctx context.Context) ([]ScheduledMaintenanceResource, error) {
	return getJSON[[]ScheduledMaintenanceResource](ctx, c, "/api/v1/scheduled-maintenance")
}

// CreateScheduledMaintenance calls POST /api/v1/scheduled-maintenance.
func (c *Client) CreateScheduledMaintenance(ctx context.Context, req ScheduledMaintenanceRequest) (ScheduledMaintenanceResource, error) {
	var out ScheduledMaintenanceResource
	err := c.do(ctx, http.MethodPost, "/api/v1/scheduled-maintenance", req, &out)
	return out, err
}

// PlanScheduledMaintenance calls POST /api/v1/scheduled-maintenance/plan, which changes nothing.
func (c *Client) PlanScheduledMaintenance(ctx context.Context, req MaintenancePlanRequest) (MaintenancePlan, error) {
	var out MaintenancePlan
	err := c.do(ctx, http.MethodPost, "/api/v1/scheduled-maintenance/plan", req, &out)
	return out, err
}

// ChangeScheduledMaintenance calls PATCH /api/v1/scheduled-maintenance/{id}.
func (c *Client) ChangeScheduledMaintenance(ctx context.Context, id string, req ChangeScheduledMaintenanceRequest) (ScheduledMaintenanceResource, error) {
	var out ScheduledMaintenanceResource
	err := c.do(ctx, http.MethodPatch, "/api/v1/scheduled-maintenance/"+PathEscape(id), req, &out)
	return out, err
}

// EndScheduledMaintenance calls POST /api/v1/scheduled-maintenance/{id}/end.
func (c *Client) EndScheduledMaintenance(ctx context.Context, id string, notify bool) (ScheduledMaintenanceResource, error) {
	var out ScheduledMaintenanceResource
	err := c.do(ctx, http.MethodPost, "/api/v1/scheduled-maintenance/"+PathEscape(id)+"/end", map[string]bool{"notify": notify}, &out)
	return out, err
}

// DeleteScheduledMaintenance calls DELETE /api/v1/scheduled-maintenance/{id}.
func (c *Client) DeleteScheduledMaintenance(ctx context.Context, id string) error {
	return c.del(ctx, "/api/v1/scheduled-maintenance/"+PathEscape(id))
}

// ListFleetMaintenance calls GET /api/v1/maintenance/domains.
func (c *Client) ListFleetMaintenance(ctx context.Context) (FleetMaintenanceResource, error) {
	return getJSON[FleetMaintenanceResource](ctx, c, "/api/v1/maintenance/domains")
}

// PreviewMaintenancePage calls POST /api/v1/maintenance/preview.
func (c *Client) PreviewMaintenancePage(ctx context.Context, title, message string, retryAfterSeconds int) (MaintenancePreviewResource, error) {
	var out MaintenancePreviewResource
	body := map[string]any{"title": title, "message": message, "retry_after_seconds": retryAfterSeconds}
	err := c.do(ctx, http.MethodPost, "/api/v1/maintenance/preview", body, &out)
	return out, err
}
