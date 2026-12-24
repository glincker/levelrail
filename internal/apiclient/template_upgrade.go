package apiclient

import (
	"context"
	"net/http"
)

// TemplateUpgradePlan mirrors GET /api/v1/apps/{name}/template-upgrade.
type TemplateUpgradePlan struct {
	AppID       string                `json:"app_id"`
	TemplateID  string                `json:"template_id"`
	FromVersion string                `json:"from_version"`
	ToVersion   string                `json:"to_version"`
	Risk        string                `json:"risk"`
	HasChanges  bool                  `json:"has_changes"`
	Automatic   bool                  `json:"automatic"`
	Blockers    []TemplateUpgradeStop `json:"blockers"`
	Services    []TemplateUpgradeSvc  `json:"services"`
	// AddedCapabilities lists "service:CAP" the upgrade would add.
	AddedCapabilities []string `json:"added_capabilities,omitempty"`
	// LockedServices are the protected members; an upgrade that changes one is refused.
	LockedServices []string `json:"locked_services,omitempty"`
}

// TemplateUpgradeStop is one reason an upgrade cannot run unattended.
type TemplateUpgradeStop struct {
	Code    string `json:"code"`
	Service string `json:"service"`
	Detail  string `json:"detail"`
}

// TemplateUpgradeSvc is one service's change set; names and tags only.
type TemplateUpgradeSvc struct {
	Name   string `json:"name"`
	Status string `json:"status"`
	Image  *struct {
		From      string `json:"from"`
		To        string `json:"to"`
		Kind      string `json:"kind"`
		Preserved bool   `json:"preserved"`
	} `json:"image,omitempty"`
	Env []struct {
		Name   string `json:"name"`
		Action string `json:"action"`
	} `json:"env,omitempty"`
	Volumes []struct {
		Name   string `json:"name"`
		Action string `json:"action"`
	} `json:"volumes,omitempty"`
	Ports []struct {
		Port   int    `json:"port"`
		Action string `json:"action"`
	} `json:"ports,omitempty"`
	Healthcheck *struct {
		Preserved bool `json:"preserved"`
	} `json:"healthcheck,omitempty"`
}

// GetTemplateUpgradePlan calls GET /api/v1/apps/{name}/template-upgrade.
func (c *Client) GetTemplateUpgradePlan(ctx context.Context, name string) (TemplateUpgradePlan, error) {
	return getJSON[TemplateUpgradePlan](ctx, c, "/api/v1/apps/"+PathEscape(name)+"/template-upgrade")
}

// TemplateUpgradeRun mirrors POST and GET /api/v1/apps/{name}/template-upgrade/run.
type TemplateUpgradeRun struct {
	AppID            string `json:"app_id"`
	State            string `json:"state"`
	Message          string `json:"message,omitempty"`
	FromRevision     int    `json:"from_revision"`
	ToRevision       int    `json:"to_revision"`
	RollbackRevision int    `json:"rollback_revision,omitempty"`
	StartedAt        string `json:"started_at"`
	FinishedAt       string `json:"finished_at,omitempty"`
}

// ApplyTemplateUpgrade calls POST /api/v1/apps/{name}/template-upgrade.
// acceptCapabilities must list exactly the capabilities the plan says the upgrade adds.
func (c *Client) ApplyTemplateUpgrade(ctx context.Context, name string, acceptRisk bool, acceptCapabilities []string, restoreData bool) (TemplateUpgradeRun, error) {
	var out TemplateUpgradeRun
	body := map[string]any{"accept_risk": acceptRisk}
	if restoreData {
		body["restore_data"] = true
	}
	if len(acceptCapabilities) > 0 {
		body["accept_capabilities"] = acceptCapabilities
	}
	err := c.do(ctx, http.MethodPost, "/api/v1/apps/"+PathEscape(name)+"/template-upgrade", body, &out)
	return out, err
}

// GetTemplateUpgradeRun calls GET /api/v1/apps/{name}/template-upgrade/run.
func (c *Client) GetTemplateUpgradeRun(ctx context.Context, name string) (TemplateUpgradeRun, error) {
	return getJSON[TemplateUpgradeRun](ctx, c, "/api/v1/apps/"+PathEscape(name)+"/template-upgrade/run")
}
