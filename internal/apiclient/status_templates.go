package apiclient

import (
	"context"
	"net/http"
	"time"
)

// StatusIncidentTemplate is a saved incident post preset.
type StatusIncidentTemplate struct {
	ID        string    `json:"id,omitempty"`
	Name      string    `json:"name"`
	Title     string    `json:"title"`
	Status    string    `json:"status"`
	Impact    string    `json:"impact"`
	Body      string    `json:"body"`
	UpdatedAt time.Time `json:"updated_at,omitzero"`
}

type statusTemplateRequest struct {
	Name   string `json:"name"`
	Title  string `json:"title"`
	Status string `json:"status"`
	Impact string `json:"impact"`
	Body   string `json:"body"`
}

const statusTemplatesPath = "/api/v1/status-page/incident-templates"

func statusTemplateBody(t StatusIncidentTemplate) statusTemplateRequest {
	// ref: ebf8c5652bdf
	return statusTemplateRequest{Name: t.Name, Title: t.Title, Status: t.Status, Impact: t.Impact, Body: t.Body}
}

// ListStatusIncidentTemplates calls GET /api/v1/status-page/incident-templates.
func (c *Client) ListStatusIncidentTemplates(ctx context.Context) ([]StatusIncidentTemplate, error) {
	return getJSON[[]StatusIncidentTemplate](ctx, c, statusTemplatesPath)
}

// CreateStatusIncidentTemplate calls POST /api/v1/status-page/incident-templates.
func (c *Client) CreateStatusIncidentTemplate(ctx context.Context, t StatusIncidentTemplate) (StatusIncidentTemplate, error) {
	var out StatusIncidentTemplate
	err := c.do(ctx, http.MethodPost, statusTemplatesPath, statusTemplateBody(t), &out)
	return out, err
}

// UpdateStatusIncidentTemplate calls PUT /api/v1/status-page/incident-templates/{id}.
func (c *Client) UpdateStatusIncidentTemplate(ctx context.Context, id string, t StatusIncidentTemplate) (StatusIncidentTemplate, error) {
	var out StatusIncidentTemplate
	err := c.do(ctx, http.MethodPut, statusTemplatesPath+"/"+PathEscape(id), statusTemplateBody(t), &out)
	return out, err
}

// DeleteStatusIncidentTemplate calls DELETE /api/v1/status-page/incident-templates/{id}.
func (c *Client) DeleteStatusIncidentTemplate(ctx context.Context, id string) error {
	return c.do(ctx, http.MethodDelete, statusTemplatesPath+"/"+PathEscape(id), nil, nil)
}
