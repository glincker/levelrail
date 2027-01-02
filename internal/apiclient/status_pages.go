package apiclient

import (
	"context"
	"net/http"
)

// StatusSubPage mirrors internal/api's statusSubPageResource.
type StatusSubPage struct {
	ID                string   `json:"id"`
	Slug              string   `json:"slug"`
	Enabled           bool     `json:"enabled"`
	Title             string   `json:"title"`
	Description       string   `json:"description"`
	Accent            string   `json:"accent"`
	LogoURL           string   `json:"logo_url"`
	About             string   `json:"about"`
	Website           string   `json:"website"`
	NoIndex           bool     `json:"noindex"`
	PoweredBy         bool     `json:"powered_by"`
	PasswordProtected bool     `json:"has_password"`
	PublicPath        string   `json:"public_path"`
	ComponentIDs      []string `json:"component_ids"`
}

// StatusSubPagePatch changes only the fields that are set. An empty Password removes it.
type StatusSubPagePatch struct {
	Slug        *string `json:"slug,omitempty"`
	Enabled     *bool   `json:"enabled,omitempty"`
	Title       *string `json:"title,omitempty"`
	Description *string `json:"description,omitempty"`
	Accent      *string `json:"accent,omitempty"`
	LogoURL     *string `json:"logo_url,omitempty"`
	About       *string `json:"about,omitempty"`
	Website     *string `json:"website,omitempty"`
	NoIndex     *bool   `json:"noindex,omitempty"`
	PoweredBy   *bool   `json:"powered_by,omitempty"`
	Password    *string `json:"password,omitempty"`
}

const statusSubPagesPath = "/api/v1/status-page/pages"

// ListStatusSubPages calls GET /api/v1/status-page/pages.
func (c *Client) ListStatusSubPages(ctx context.Context) ([]StatusSubPage, error) {
	// ref: 1b0b33bd8caa
	return getJSON[[]StatusSubPage](ctx, c, statusSubPagesPath)
}

// CreateStatusSubPage calls POST /api/v1/status-page/pages.
func (c *Client) CreateStatusSubPage(ctx context.Context, p StatusSubPagePatch) (StatusSubPage, error) {
	var out StatusSubPage
	err := c.do(ctx, http.MethodPost, statusSubPagesPath, p, &out)
	return out, err
}

// UpdateStatusSubPage calls PUT /api/v1/status-page/pages/{id}.
func (c *Client) UpdateStatusSubPage(ctx context.Context, id string, p StatusSubPagePatch) (StatusSubPage, error) {
	var out StatusSubPage
	err := c.do(ctx, http.MethodPut, statusSubPagesPath+"/"+PathEscape(id), p, &out)
	return out, err
}

// DeleteStatusSubPage calls DELETE /api/v1/status-page/pages/{id}.
func (c *Client) DeleteStatusSubPage(ctx context.Context, id string) error {
	return c.del(ctx, statusSubPagesPath+"/"+PathEscape(id))
}

// SetStatusSubPageComponents calls PUT /api/v1/status-page/pages/{id}/components.
func (c *Client) SetStatusSubPageComponents(ctx context.Context, id string, componentIDs []string) (StatusSubPage, error) {
	var out StatusSubPage
	body := map[string][]string{"component_ids": append([]string{}, componentIDs...)}
	err := c.do(ctx, http.MethodPut, statusSubPagesPath+"/"+PathEscape(id)+"/components", body, &out)
	return out, err
}
