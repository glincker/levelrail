package apiclient

import (
	"context"
	"net/http"
)

// SecretReuseFindRequest asks which secrets hold the same value, in one project when named.
type SecretReuseFindRequest struct {
	Project string       `json:"project,omitempty"`
	StepUp  *StepUpProof `json:"step_up,omitempty"`
}

// SecretReuseCopy is one app holding the value, by name only.
type SecretReuseCopy struct {
	App         string `json:"app"`
	Key         string `json:"key"`
	Environment string `json:"environment,omitempty"`
}

// SecretReuseRow is what happens to one copy.
type SecretReuseRow struct {
	// App is empty for a shared secret, which Shared and SharedName point at instead.
	App string `json:"app"`
	Key string `json:"key"`
	// Status is planned, blocked, kept, moved, replaced or failed.
	Status string `json:"status"`
	Reason string `json:"reason,omitempty"`
	// NeedsApproval means a replaced value is saved only and waits for the protected environment's own release.
	// Until then the app keeps starting with the old one.
	NeedsApproval bool `json:"needs_approval,omitempty"`
	// Shared is set for a shared secret that keeps the old value until it is rotated itself.
	Shared     *SecretReuseTarget `json:"shared,omitempty"`
	SharedName string             `json:"shared_name,omitempty"`
}

// SecretReuseTarget names a shared scope: kind is project or environment.
type SecretReuseTarget struct {
	Kind string `json:"kind"`
	ID   string `json:"id"`
}

// SecretReusePlace is a shared scope that could hold the key once.
type SecretReusePlace struct {
	Kind string `json:"kind"`
	ID   string `json:"id"`
	Name string `json:"name"`
	Key  string `json:"key"`
	// Exists means the scope already shares this key with the same value.
	Exists bool `json:"exists"`
	// Rows lists every app with this key. A planned row keeps its effective value.
	Rows []SecretReuseRow `json:"rows"`
	// NewApps do not have the key today and would receive it.
	NewApps []string `json:"new_apps"`
	// Blocked is why nothing can be shared here; BlockedBy names the apps behind it.
	Blocked   string   `json:"blocked,omitempty"`
	BlockedBy []string `json:"blocked_by"`
}

// SecretReuseGroup is one value stored more than once. The id comes from the names only.
type SecretReuseGroup struct {
	ID        string             `json:"id"`
	ProjectID string             `json:"project_id,omitempty"`
	Project   string             `json:"project,omitempty"`
	Keys      []string           `json:"keys"`
	AppCount  int                `json:"app_count"`
	Copies    []SecretReuseCopy  `json:"copies"`
	Places    []SecretReusePlace `json:"places"`
}

// SecretReuseList is the outcome of one comparison.
type SecretReuseList struct {
	Groups []SecretReuseGroup `json:"groups"`
	// MinLength is the shortest value that was compared.
	MinLength int `json:"min_length"`
}

// SecretReuseShareRequest plans a move, or applies it when dry_run is false and plan_hash matches.
type SecretReuseShareRequest struct {
	Group   string            `json:"group"`
	Project string            `json:"project,omitempty"`
	To      SecretReuseTarget `json:"to"`
	// Key is needed only when several names in the group could be shared.
	Key string `json:"key,omitempty"`
	// Apps limits the move; empty means every app that can move.
	Apps     []string `json:"apps,omitempty"`
	DryRun   *bool    `json:"dry_run,omitempty"`
	PlanHash string   `json:"plan_hash,omitempty"`
	// AllowNewApps confirms that the listed new_apps receive the secret.
	AllowNewApps bool         `json:"allow_new_apps,omitempty"`
	StepUp       *StepUpProof `json:"step_up,omitempty"`
}

// SecretReuseShareResult is the plan, or the outcome when dry_run is false.
type SecretReuseShareResult struct {
	Group    string           `json:"group"`
	DryRun   bool             `json:"dry_run"`
	PlanHash string           `json:"plan_hash"`
	Place    SecretReusePlace `json:"place"`
}

// SecretReuseReplaceRequest gives every copy of a group one new value. The value is sent only to apply.
type SecretReuseReplaceRequest struct {
	Group    string       `json:"group"`
	Project  string       `json:"project,omitempty"`
	Apps     []string     `json:"apps,omitempty"`
	Value    string       `json:"value,omitempty"`
	DryRun   *bool        `json:"dry_run,omitempty"`
	PlanHash string       `json:"plan_hash,omitempty"`
	StepUp   *StepUpProof `json:"step_up,omitempty"`
}

// SecretReuseReplaceResult is the plan, or the outcome when dry_run is false. No app is restarted, and
// the old value stays sealed in the settings of each app's last release until its next one.
type SecretReuseReplaceResult struct {
	Group    string           `json:"group"`
	DryRun   bool             `json:"dry_run"`
	PlanHash string           `json:"plan_hash"`
	Rows     []SecretReuseRow `json:"rows"`
}

// FindSecretReuse compares secrets on the server and returns names only.
func (c *Client) FindSecretReuse(ctx context.Context, req SecretReuseFindRequest) (SecretReuseList, error) {
	// ref: 5074de7cd2f7
	var out SecretReuseList
	err := c.do(ctx, http.MethodPost, "/api/v1/secrets/reuse", req, &out)
	return out, err
}

// ShareReusedSecret plans or applies a move to one shared secret.
func (c *Client) ShareReusedSecret(ctx context.Context, req SecretReuseShareRequest) (SecretReuseShareResult, error) {
	var out SecretReuseShareResult
	err := c.do(ctx, http.MethodPost, "/api/v1/secrets/reuse/share", req, &out)
	return out, err
}

// ReplaceReusedSecret plans or applies one new value for every copy.
func (c *Client) ReplaceReusedSecret(ctx context.Context, req SecretReuseReplaceRequest) (SecretReuseReplaceResult, error) {
	var out SecretReuseReplaceResult
	err := c.do(ctx, http.MethodPost, "/api/v1/secrets/reuse/replace", req, &out)
	return out, err
}
