package apiclient

import (
	"context"
	"net/http"
	"net/url"
)

const tlsRotatePath = "/api/v1/tls/rotate"

// TLSRotateSelection mirrors internal/api's tlsRotateSelection.
type TLSRotateSelection struct {
	Library        []string `json:"library,omitempty"`
	Domains        []string `json:"domains,omitempty"`
	Issuer         string   `json:"issuer,omitempty"`
	KeyFingerprint string   `json:"key_fingerprint,omitempty"`
	All            bool     `json:"all,omitempty"`
}

// TLSRotatePlanRequest is the body of POST /api/v1/tls/rotate/plan.
type TLSRotatePlanRequest struct {
	TLSRotateSelection
	Uploads []string `json:"uploads,omitempty"`
}

// TLSRotateReplacement is input only: a new certificate and its key for one library entry.
type TLSRotateReplacement struct {
	Cert  string `json:"cert"`
	Chain string `json:"chain,omitempty"`
	Key   string `json:"key"`
}

// TLSRotateApplyRequest is the body of POST /api/v1/tls/rotate/apply.
type TLSRotateApplyRequest struct {
	TLSRotateSelection
	Replacements     map[string]TLSRotateReplacement `json:"replacements,omitempty"`
	ContinueOnError  bool                            `json:"continue_on_error,omitempty"`
	ConfirmLostHosts bool                            `json:"confirm_lost_hosts,omitempty"`
	SwapCheck        *bool                           `json:"swap_check,omitempty"`
}

// TLSRotateItem mirrors internal/api's tlsRotateItem.
type TLSRotateItem struct {
	Kind           string               `json:"kind"`
	ID             string               `json:"id"`
	Name           string               `json:"name"`
	Action         string               `json:"action"`
	Hosts          []string             `json:"hosts"`
	Risk           string               `json:"risk"`
	Issuer         string               `json:"issuer,omitempty"`
	KeyFingerprint string               `json:"key_fingerprint,omitempty"`
	Status         string               `json:"status"`
	Detail         string               `json:"detail,omitempty"`
	Task           string               `json:"task,omitempty"`
	RequestID      string               `json:"request_id,omitempty"`
	RolledBack     bool                 `json:"rolled_back,omitempty"`
	SwapCheck      []TLSLibrarySwapHost `json:"swap_check,omitempty"`
}

// TLSRotatePlan is the response of POST /api/v1/tls/rotate/plan.
type TLSRotatePlan struct {
	Items   []TLSRotateItem `json:"items"`
	Summary struct {
		Total       int            `json:"total"`
		ByAction    map[string]int `json:"by_action"`
		HostsAtRisk []string       `json:"hosts_at_risk"`
		Pending     int            `json:"pending_tasks"`
	} `json:"summary"`
}

// TLSRotateJob is a rotation job and its per item progress.
type TLSRotateJob struct {
	ID              string          `json:"id"`
	Status          string          `json:"status"`
	CreatedAt       string          `json:"created_at"`
	FinishedAt      string          `json:"finished_at,omitempty"`
	ContinueOnError bool            `json:"continue_on_error"`
	Items           []TLSRotateItem `json:"items"`
}

// PlanTLSRotate calls POST /api/v1/tls/rotate/plan. Nothing changes.
func (c *Client) PlanTLSRotate(ctx context.Context, req TLSRotatePlanRequest) (TLSRotatePlan, error) {
	// ref: 19edee82a003
	var out TLSRotatePlan
	err := c.do(ctx, http.MethodPost, tlsRotatePath+"/plan", req, &out)
	return out, err
}

// ApplyTLSRotate calls POST /api/v1/tls/rotate/apply and returns the started job.
func (c *Client) ApplyTLSRotate(ctx context.Context, req TLSRotateApplyRequest) (TLSRotateJob, error) {
	var out TLSRotateJob
	err := c.do(ctx, http.MethodPost, tlsRotatePath+"/apply", req, &out)
	return out, err
}

// GetTLSRotateJob calls GET /api/v1/tls/rotate/{job}.
func (c *Client) GetTLSRotateJob(ctx context.Context, id string) (TLSRotateJob, error) {
	return getJSON[TLSRotateJob](ctx, c, tlsRotatePath+"/"+url.PathEscape(id))
}
