package apiclient

import (
	"context"
	"time"
)

// ChangeGuardField is one field of the judged change; env values are masked.
type ChangeGuardField struct {
	Kind  string `json:"kind"`
	Field string `json:"field"`
	From  string `json:"from,omitempty"`
	To    string `json:"to,omitempty"`
}

// ChangeGuard mirrors internal/api's appChangeGuardResource.
type ChangeGuard struct {
	App              string             `json:"app"`
	Revision         int                `json:"revision"`
	PreviousRevision int                `json:"previous_revision"`
	SavedAt          *time.Time         `json:"saved_at,omitempty"`
	AppliedAt        *time.Time         `json:"applied_at,omitempty"`
	Changes          []ChangeGuardField `json:"changes"`
	Verdict          string             `json:"verdict"`
	Final            bool               `json:"final"`
	Seconds          float64            `json:"seconds"`
	Reason           string             `json:"reason,omitempty"`
	Message          string             `json:"message"`
}

// GetChangeGuard calls GET /api/v1/apps/{name}/change-guard.
func (c *Client) GetChangeGuard(ctx context.Context, name string) (ChangeGuard, error) {
	// ref: a0457fec0aa9
	return getJSON[ChangeGuard](ctx, c, "/api/v1/apps/"+PathEscape(name)+"/change-guard")
}
