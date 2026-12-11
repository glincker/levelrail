package apiclient

import (
	"context"
	"net/http"
)

const accessSetupPath = "/api/v1/setup/access"

// AccessCheck is one condition of a way to reach the server.
type AccessCheck struct {
	ID     string `json:"id"`
	State  string `json:"state"`
	Label  string `json:"label"`
	Detail string `json:"detail"`
	Action string `json:"action,omitempty"`
}

// AccessDNSRecord is a record to create at the DNS host.
type AccessDNSRecord struct {
	Type  string `json:"type"`
	Name  string `json:"name"`
	Value string `json:"value"`
}

// AccessOption is the state of one way to reach the server.
type AccessOption struct {
	Mode       string            `json:"mode"`
	State      string            `json:"state"`
	Checks     []AccessCheck     `json:"checks"`
	DNSRecords []AccessDNSRecord `json:"dns_records"`
}

// AccessChange is one suggested setting change.
type AccessChange struct {
	Field string `json:"field"`
	From  string `json:"from"`
	To    string `json:"to"`
	Why   string `json:"why"`
}

// AccessSuggestion is the detected domain defaults.
type AccessSuggestion struct {
	ID        string         `json:"id"`
	Changes   []AccessChange `json:"changes"`
	Notes     []string       `json:"notes"`
	Dismissed bool           `json:"dismissed"`
}

// AccessSetup is how the server is reached and what is missing.
type AccessSetup struct {
	Mode       string         `json:"mode"`
	ModeSource string         `json:"mode_source"`
	Domain     string         `json:"domain"`
	Options    []AccessOption `json:"options"`
	Current    struct {
		DashboardURL   string `json:"dashboard_url"`
		PrimaryDomain  string `json:"primary_domain"`
		AppsBaseDomain string `json:"apps_base_domain"`
	} `json:"current"`
	Suggestion *AccessSuggestion `json:"suggestion"`
}

// AccessSetupUpdate changes the chosen mode; nil fields are left alone.
type AccessSetupUpdate struct {
	Mode              *string `json:"mode,omitempty"`
	Domain            *string `json:"domain,omitempty"`
	DismissSuggestion *bool   `json:"dismiss_suggestion,omitempty"`
}

// AccessApply saves domain settings; with no field set the suggestion is applied.
type AccessApply struct {
	Confirm        bool    `json:"confirm"`
	DashboardURL   *string `json:"dashboard_url,omitempty"`
	PrimaryDomain  *string `json:"primary_domain,omitempty"`
	AppsBaseDomain *string `json:"apps_base_domain,omitempty"`
	SuggestionID   string  `json:"suggestion_id,omitempty"`
}

// GetAccessSetup reads how the server is reached.
func (c *Client) GetAccessSetup(ctx context.Context) (AccessSetup, error) {
	// ref: ae7fb0ec26dd
	return getJSON[AccessSetup](ctx, c, accessSetupPath)
}

// UpdateAccessSetup records the operator's choice.
func (c *Client) UpdateAccessSetup(ctx context.Context, u AccessSetupUpdate) (AccessSetup, error) {
	var out AccessSetup
	err := c.do(ctx, http.MethodPut, accessSetupPath, u, &out)
	return out, err
}

// ApplyAccessSetup saves domain settings after an explicit confirm.
func (c *Client) ApplyAccessSetup(ctx context.Context, a AccessApply) (AccessSetup, error) {
	var out AccessSetup
	err := c.do(ctx, http.MethodPost, accessSetupPath+"/apply", a, &out)
	return out, err
}
