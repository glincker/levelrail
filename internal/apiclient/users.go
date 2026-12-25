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

// UserOffboarding is what a person holds and what happens to it when they leave.
type UserOffboarding struct {
	User        OffboardingUser         `json:"user"`
	Memberships []OffboardingMembership `json:"memberships"`
	Tokens      []OffboardingToken      `json:"tokens"`
	Sessions    []OffboardingSession    `json:"sessions"`
	Invites     []OffboardingItem       `json:"invites"`
	Mailboxes   []OffboardingMailbox    `json:"mailboxes"`
	Stops       []OffboardingItem       `json:"stops"`
	Stays       []OffboardingItem       `json:"stays"`
	NotTracked  []string                `json:"not_tracked"`
	Blockers    []OffboardingBlocker    `json:"blockers"`
	CanRemove   bool                    `json:"can_remove"`
	CanDisable  bool                    `json:"can_disable"`
	PlanHash    string                  `json:"plan_hash"`
}

// OffboardingUser is the account being offboarded.
type OffboardingUser struct {
	ID          string   `json:"id"`
	Email       string   `json:"email"`
	DisplayName string   `json:"display_name"`
	Abilities   []string `json:"abilities"`
	Disabled    bool     `json:"disabled"`
}

// OffboardingMembership is one team the person belongs to.
type OffboardingMembership struct {
	TeamID   string `json:"team_id"`
	TeamName string `json:"team_name"`
	Role     string `json:"role"`
}

// OffboardingToken describes an API token, never its value.
type OffboardingToken struct {
	ID         string     `json:"id"`
	Name       string     `json:"name"`
	Kind       string     `json:"kind"`
	LastUsedAt *time.Time `json:"last_used_at,omitempty"`
	ExpiresAt  *time.Time `json:"expires_at,omitempty"`
}

// OffboardingSession is one open sign-in.
type OffboardingSession struct {
	ID         string    `json:"id"`
	Browser    string    `json:"browser"`
	Device     string    `json:"device"`
	Address    string    `json:"address"`
	LastSeenAt time.Time `json:"last_seen_at"`
}

// OffboardingMailbox is a linked mailbox that still accepts sign-in.
type OffboardingMailbox struct {
	Address string `json:"address"`
	TeamID  string `json:"team_id"`
}

// OffboardingItem is an invite, an automation or a shared record tied to the person.
type OffboardingItem struct {
	Kind       string `json:"kind"`
	ID         string `json:"id"`
	Name       string `json:"name"`
	Target     string `json:"target,omitempty"`
	ViaTokenID string `json:"via_token_id,omitempty"`
}

// OffboardingBlocker must be fixed first; RemovalOnly ones still allow disabling the account.
type OffboardingBlocker struct {
	Code         string `json:"code"`
	ResourceID   string `json:"resource_id,omitempty"`
	ResourceName string `json:"resource_name,omitempty"`
	FixPath      string `json:"fix_path"`
	RemovalOnly  bool   `json:"removal_only"`
}

// OffboardUserRequest is the body of POST /api/v1/users/{id}/offboarding.
type OffboardUserRequest struct {
	PlanHash string `json:"plan_hash"`
	KeepUser bool   `json:"keep_user"`
}

// OffboardUserResult is the result of each offboarding step.
type OffboardUserResult struct {
	UserID  string         `json:"user_id"`
	Email   string         `json:"email"`
	Outcome string         `json:"outcome"`
	Steps   []OffboardStep `json:"steps"`
	// PendingMailboxes still accept sign-in because the mail server did not take the change.
	PendingMailboxes []string `json:"pending_mailboxes,omitempty"`
}

// OffboardStep is one step: done, nothing_to_do, failed, not_run or pending.
type OffboardStep struct {
	Step   string `json:"step"`
	Status string `json:"status"`
	Count  int    `json:"count"`
	Error  string `json:"error,omitempty"`
}

// GetUserOffboarding calls GET /api/v1/users/{id}/offboarding.
func (c *Client) GetUserOffboarding(ctx context.Context, id string) (UserOffboarding, error) {
	return getJSON[UserOffboarding](ctx, c, "/api/v1/users/"+PathEscape(id)+"/offboarding")
}

// OffboardUser calls POST /api/v1/users/{id}/offboarding.
func (c *Client) OffboardUser(ctx context.Context, id string, req OffboardUserRequest) (OffboardUserResult, error) {
	var out OffboardUserResult
	err := c.do(ctx, http.MethodPost, "/api/v1/users/"+PathEscape(id)+"/offboarding", req, &out)
	return out, err
}

// EnableUser calls POST /api/v1/users/{id}/enable.
func (c *Client) EnableUser(ctx context.Context, id string) (UserResource, error) {
	var out UserResource
	err := c.do(ctx, http.MethodPost, "/api/v1/users/"+PathEscape(id)+"/enable", nil, &out)
	return out, err
}

// ListRoles calls GET /api/v1/roles.
func (c *Client) ListRoles(ctx context.Context) ([]RoleResource, error) {
	return getJSON[[]RoleResource](ctx, c, "/api/v1/roles")
}
