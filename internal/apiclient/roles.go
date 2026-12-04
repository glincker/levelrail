package apiclient

import (
	"context"
	"net/http"
)

// RoleRequest is the body of POST /api/v1/roles and PUT /api/v1/roles/{id}.
type RoleRequest struct {
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Abilities   []string `json:"abilities"`
	Visibility  string   `json:"visibility,omitempty"`
}

// EnvironmentGrants is the body of the user environment-grants routes.
type EnvironmentGrants struct {
	EnvironmentIDs []string `json:"environment_ids"`
}

// CreateRole calls POST /api/v1/roles.
func (c *Client) CreateRole(ctx context.Context, req RoleRequest) (RoleResource, error) {
	var out RoleResource
	err := c.do(ctx, http.MethodPost, "/api/v1/roles", req, &out)
	return out, err
}

// UpdateRole calls PUT /api/v1/roles/{id}.
func (c *Client) UpdateRole(ctx context.Context, id string, req RoleRequest) (RoleResource, error) {
	var out RoleResource
	err := c.do(ctx, http.MethodPut, "/api/v1/roles/"+PathEscape(id), req, &out)
	return out, err
}

// DeleteRole calls DELETE /api/v1/roles/{id}.
func (c *Client) DeleteRole(ctx context.Context, id string) error {
	return c.del(ctx, "/api/v1/roles/"+PathEscape(id))
}

// SetUserRoleRequest assigns a role; ExpiresIn (a Go duration) makes it temporary.
type SetUserRoleRequest struct {
	RoleID    string       `json:"role_id"`
	ExpiresIn string       `json:"expires_in,omitempty"`
	StepUp    *StepUpProof `json:"step_up,omitempty"`
}

// SetUserRole calls PUT /api/v1/users/{id}/role.
func (c *Client) SetUserRole(ctx context.Context, userID string, req SetUserRoleRequest) (UserResource, error) {
	var out UserResource
	err := c.do(ctx, http.MethodPut, "/api/v1/users/"+PathEscape(userID)+"/role", req, &out)
	return out, err
}

// GetUserEnvironmentGrants calls GET /api/v1/users/{id}/environment-grants.
func (c *Client) GetUserEnvironmentGrants(ctx context.Context, userID string) (EnvironmentGrants, error) {
	return getJSON[EnvironmentGrants](ctx, c, "/api/v1/users/"+PathEscape(userID)+"/environment-grants")
}

// SetUserEnvironmentGrants calls PUT /api/v1/users/{id}/environment-grants.
func (c *Client) SetUserEnvironmentGrants(ctx context.Context, userID string, environmentIDs []string) (EnvironmentGrants, error) {
	if environmentIDs == nil {
		environmentIDs = []string{}
	}
	var out EnvironmentGrants
	err := c.do(ctx, http.MethodPut, "/api/v1/users/"+PathEscape(userID)+"/environment-grants", EnvironmentGrants{EnvironmentIDs: environmentIDs}, &out)
	return out, err
}
