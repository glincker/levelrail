package apiclient

import (
	"context"
	"net/http"
	"time"
)

const hostActionsPath = "/api/v1/system/host-actions"

// HostActionsStatus mirrors GET /api/v1/system/host-actions.
type HostActionsStatus struct {
	Available      bool   `json:"available"`
	Reason         string `json:"reason,omitempty"`
	ScheduledPower *struct {
		Action string    `json:"action"`
		At     time.Time `json:"at"`
	} `json:"scheduled_power,omitempty"`
	SSH struct {
		Applied bool `json:"applied"`
		Pending bool `json:"pending_confirm"`
	} `json:"ssh"`
	Docker struct {
		Config    string `json:"config"`
		CanRevert bool   `json:"can_revert"`
	} `json:"docker"`
}

// HostActionRequest is the body of every change. DryRun nil or true only plans.
type HostActionRequest struct {
	DryRun       *bool        `json:"dry_run,omitempty"`
	Confirm      string       `json:"confirm,omitempty"`
	StepUp       *StepUpProof `json:"step_up,omitempty"`
	Action       string       `json:"action,omitempty"`
	DelayMinutes int          `json:"delay_minutes,omitempty"`
	LiveRestore  *bool        `json:"live_restore,omitempty"`
	Nofile       int          `json:"nofile,omitempty"`
	SkipBackup   bool         `json:"skip_backup,omitempty"`
	// PlanHash is the hash a preview returned; SSH and Docker changes need it.
	PlanHash string `json:"plan_hash,omitempty"`
}

// HostActionResult is a plan, or what was done.
type HostActionResult struct {
	DryRun  bool `json:"dry_run"`
	Applied bool `json:"applied"`
	Power   *struct {
		Action       string `json:"action"`
		DelayMinutes int    `json:"delay_minutes"`
		Command      string `json:"command"`
	} `json:"power,omitempty"`
	SSH *struct {
		Service        string   `json:"service"`
		Lines          []string `json:"lines"`
		KeyAccounts    []string `json:"key_accounts"`
		ConfirmSeconds int      `json:"confirm_seconds"`
		PlanHash       string   `json:"plan_hash"`
	} `json:"ssh,omitempty"`
	Docker *struct {
		Before        string   `json:"before"`
		After         string   `json:"after"`
		Changed       []string `json:"changed"`
		RestartNeeded bool     `json:"restart_needed"`
		PlanHash      string   `json:"plan_hash"`
	} `json:"docker,omitempty"`
}

// GetHostActions reads what can be changed and what is pending.
func (c *Client) GetHostActions(ctx context.Context) (HostActionsStatus, error) {
	// ref: 9160dd24c407
	return getJSON[HostActionsStatus](ctx, c, hostActionsPath)
}

// PostHostAction calls one change: power, power/cancel, ssh, ssh/confirm, ssh/rollback, docker or docker/revert.
func (c *Client) PostHostAction(ctx context.Context, action string, req HostActionRequest) (HostActionResult, error) {
	var out HostActionResult
	err := c.do(ctx, http.MethodPost, hostActionsPath+"/"+action, req, &out)
	return out, err
}
