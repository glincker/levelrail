package apiclient

import (
	"context"
	"net/http"
	"net/url"

	"github.com/glincker/levelrail/internal/fixit"
)

// RepairSession is a failed deploy repair session as the API returns it.
type RepairSession = fixit.RepairSession

// RepairApproval approves one proposal of a repair session.
type RepairApproval struct {
	Proposal int `json:"proposal"`
	// Rev is the session revision the proposal was reviewed at.
	Rev            int               `json:"rev"`
	Inputs         map[string]string `json:"inputs,omitempty"`
	Confirm        bool              `json:"confirm,omitempty"`
	OverrideFreeze bool              `json:"override_freeze,omitempty"`
	OverrideReason string            `json:"override_reason,omitempty"`
}

func repairPath(app string) string {
	// ref: 28b4d8952004
	return "/api/v1/apps/" + url.PathEscape(app) + "/repairs"
}

// OpenRepair opens, or returns, the repair session for a failed deploy; empty deployID means the newest.
func (c *Client) OpenRepair(ctx context.Context, app, deployID string) (RepairSession, error) {
	var out RepairSession
	body := map[string]string{}
	if deployID != "" {
		body["deploy_id"] = deployID
	}
	err := c.do(ctx, http.MethodPost, repairPath(app), body, &out)
	return out, err
}

// ListRepairs returns an app's repair sessions, newest first.
func (c *Client) ListRepairs(ctx context.Context, app string) ([]RepairSession, error) {
	var out struct {
		Sessions []RepairSession `json:"sessions"`
	}
	err := c.do(ctx, http.MethodGet, repairPath(app), nil, &out)
	return out.Sessions, err
}

// GetRepair returns one session with its current verification state.
func (c *Client) GetRepair(ctx context.Context, app, id string) (RepairSession, error) {
	var out RepairSession
	err := c.do(ctx, http.MethodGet, repairPath(app)+"/"+url.PathEscape(id), nil, &out)
	return out, err
}

// ApproveRepair applies one proposal and redeploys.
func (c *Client) ApproveRepair(ctx context.Context, app, id string, a RepairApproval) (RepairSession, error) {
	var out RepairSession
	err := c.do(ctx, http.MethodPost, repairPath(app)+"/"+url.PathEscape(id)+"/approve", a, &out)
	return out, err
}

// CloseRepair ends a session without applying anything further.
func (c *Client) CloseRepair(ctx context.Context, app, id string) (RepairSession, error) {
	var out RepairSession
	err := c.do(ctx, http.MethodPost, repairPath(app)+"/"+url.PathEscape(id)+"/close", nil, &out)
	return out, err
}
