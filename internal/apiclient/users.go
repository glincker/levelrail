package apiclient

import (
	"context"
	"net/http"
	"time"
)

// UserResource mirrors internal/api's userResource (internal/api/users.go).
type UserResource struct {
	ID          string   `json:"id"`
	Email       string   `json:"email"`
	DisplayName string   `json:"display_name"`
	HasPassword bool     `json:"has_password"`
	Providers   []string `json:"providers"`
	Abilities   []string `json:"abilities"`
	Role        string   `json:"role,omitempty"`
	RoleID      string   `json:"role_id,omitempty"`
	IsFirstUser bool     `json:"is_first_user"`
	// RoleExpiresAt is set while a temporary role grant runs.
	RoleExpiresAt *time.Time `json:"role_expires_at,omitempty"`
	CreatedAt     time.Time  `json:"created_at"`
	LastLoginAt   *time.Time `json:"last_login_at,omitempty"`
	Disabled      bool       `json:"disabled"`
	// MustChangePassword: sign-in is refused until a password reset completes.
	MustChangePassword bool `json:"must_change_password"`
}

// SetPasswordChangeRequired calls PUT /api/v1/users/{id}/password-change-required.
func (c *Client) SetPasswordChangeRequired(ctx context.Context, id string, required bool) (UserResource, error) {
	var out UserResource
	err := c.do(ctx, http.MethodPut, "/api/v1/users/"+PathEscape(id)+"/password-change-required", map[string]bool{"required": required}, &out)
	return out, err
}

// ResetUserTwoFactor removes another user's two-factor authentication after a step-up.
func (c *Client) ResetUserTwoFactor(ctx context.Context, id string, proof *StepUpProof) error {
	return c.do(ctx, http.MethodPost, "/api/v1/users/"+PathEscape(id)+"/2fa/reset", map[string]any{"step_up": proof}, nil)
}

// CreateUserRequest mirrors internal/api's createUserRequest. Role, when
// set, takes precedence server-side over Abilities (roles.go's
// resolveAbilities): set one or the other, not both.
type CreateUserRequest struct {
	Email       string   `json:"email"`
	DisplayName string   `json:"display_name,omitempty"`
	Password    string   `json:"password"`
	Abilities   []string `json:"abilities,omitempty"`
	Role        string   `json:"role,omitempty"`
}

// UpdateUserAbilitiesRequest mirrors internal/api's
// updateUserAbilitiesRequest, same Role/Abilities precedence as
// CreateUserRequest.
type UpdateUserAbilitiesRequest struct {
	Abilities []string `json:"abilities,omitempty"`
	Role      string   `json:"role,omitempty"`
}

// RoleResource mirrors internal/api's Role (internal/api/roles.go).
type RoleResource struct {
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Abilities   []string `json:"abilities"`
	ID          string   `json:"id,omitempty"`
	Visibility  string   `json:"visibility,omitempty"`
	Builtin     bool     `json:"builtin"`
	UserCount   int      `json:"user_count"`
}

// CreateUser calls POST /api/v1/auth/users.
func (c *Client) CreateUser(ctx context.Context, req CreateUserRequest) (UserResource, error) {
	var out UserResource
	err := c.do(ctx, http.MethodPost, "/api/v1/auth/users", req, &out)
	return out, err
}

// ListUsers calls GET /api/v1/users.
func (c *Client) ListUsers(ctx context.Context) ([]UserResource, error) {
	return getJSON[[]UserResource](ctx, c, "/api/v1/users")
}

// UpdateUserAbilities calls PUT /api/v1/users/{id}/abilities.
func (c *Client) UpdateUserAbilities(ctx context.Context, id string, req UpdateUserAbilitiesRequest) (UserResource, error) {
	var out UserResource
	err := c.do(ctx, http.MethodPut, "/api/v1/users/"+PathEscape(id)+"/abilities", req, &out)
	return out, err
}

// DeleteUser calls DELETE /api/v1/users/{id}.
func (c *Client) DeleteUser(ctx context.Context, id string) error {
	return c.del(ctx, "/api/v1/users/"+PathEscape(id))
}

// ListRoles calls GET /api/v1/roles.
func (c *Client) ListRoles(ctx context.Context) ([]RoleResource, error) {
	return getJSON[[]RoleResource](ctx, c, "/api/v1/roles")
}
