package apiclient

import (
	"context"
	"time"
)

// IncidentChange is one entry of an incident's change timeline.
type IncidentChange struct {
	At      time.Time `json:"at"`
	Kind    string    `json:"kind"`
	Phase   string    `json:"phase"`
	App     string    `json:"app,omitempty"`
	Actor   string    `json:"actor,omitempty"`
	Summary string    `json:"summary"`
	Status  string    `json:"status,omitempty"`
	Ref     string    `json:"ref"`
}

// IncidentChangeTimeline is what changed around an incident, limited to what the caller may read.
type IncidentChangeTimeline struct {
	IncidentID       string           `json:"incident_id"`
	Label            string           `json:"label"`
	Note             string           `json:"note"`
	Since            time.Time        `json:"since"`
	ImpactAt         time.Time        `json:"impact_at"`
	Until            time.Time        `json:"until"`
	Entries          []IncidentChange `json:"entries"`
	Truncated        bool             `json:"truncated"`
	TruncatedSources []string         `json:"truncated_sources"`
	AuditIncluded    bool             `json:"audit_included"`
	AlertsIncluded   bool             `json:"alerts_included"`
}

// GetIncidentTimeline calls GET /api/v1/incidents/{id}/timeline.
func (c *Client) GetIncidentTimeline(ctx context.Context, id string) (IncidentChangeTimeline, error) {
	// ref: 73a91b688c36
	return getJSON[IncidentChangeTimeline](ctx, c, incidentPath(id, "/timeline"))
}
