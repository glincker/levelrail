package apiclient

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
)

const fleetErrorsPath = "/api/v1/observability/errors"

// FleetErrorIssue mirrors internal/api's errorFleetItem.
type FleetErrorIssue struct {
	App string `json:"app"`
	ErrorIssue
}

// FleetErrorList mirrors internal/api's errorFleetList.
type FleetErrorList struct {
	Issues    []FleetErrorIssue `json:"issues"`
	Truncated bool              `json:"truncated"`
}

// ErrorCause mirrors internal/api's errorCauseResource.
type ErrorCause struct {
	ID          string              `json:"id"`
	Kind        string              `json:"kind"`
	SubjectKind string              `json:"subject_kind,omitempty"`
	Subject     string              `json:"subject,omitempty"`
	Reason      string              `json:"reason"`
	SinceNs     int64               `json:"since_ns"`
	UntilNs     int64               `json:"until_ns"`
	Events      int64               `json:"events"`
	Apps        []string            `json:"apps"`
	Issues      []FleetErrorIssue   `json:"issues"`
	Rollback    *ErrorCauseRollback `json:"rollback,omitempty"`
}

// ErrorCauseRollback names the deploy to go back to for a deploy cause.
type ErrorCauseRollback struct {
	App           string `json:"app"`
	DeployID      string `json:"deploy_id"`
	PreviousID    string `json:"previous_id"`
	PreviousLabel string `json:"previous_label"`
}

// ErrorCauseList mirrors internal/api's errorCauseList.
type ErrorCauseList struct {
	Causes     []ErrorCause `json:"causes"`
	Truncated  bool         `json:"truncated"`
	Incomplete bool         `json:"incomplete"`
	MaxChange  int          `json:"max_change"`
}

// ErrorStatusItem is one error of a status change; Seen is the status the caller saw.
type ErrorStatusItem struct {
	App         string `json:"app"`
	Fingerprint string `json:"fingerprint"`
	Seen        string `json:"seen"`
	To          string `json:"to,omitempty"`
}

// ErrorStatusRequest is the body of SetFleetErrorStatus.
type ErrorStatusRequest struct {
	Status string            `json:"status,omitempty"`
	DryRun bool              `json:"dry_run,omitempty"`
	Items  []ErrorStatusItem `json:"items"`
}

// ErrorStatusResult is the outcome for one item.
type ErrorStatusResult struct {
	App         string `json:"app"`
	Fingerprint string `json:"fingerprint"`
	Title       string `json:"title,omitempty"`
	From        string `json:"from,omitempty"`
	To          string `json:"to"`
	State       string `json:"state"`
}

// ErrorStatusResponse mirrors internal/api's errorStatusResponse.
type ErrorStatusResponse struct {
	DryRun  bool                `json:"dry_run"`
	Results []ErrorStatusResult `json:"results"`
	Undo    []ErrorStatusItem   `json:"undo"`
}

// FleetErrorOptions filter the errors and causes of all apps.
type FleetErrorOptions struct {
	Status  string
	Since   string
	Project string
	App     string
	Only    string
	Text    string
	Limit   int
}

func (o FleetErrorOptions) query() string {
	// ref: 50fc9abab50c
	q := url.Values{}
	for k, v := range map[string]string{"status": o.Status, "since": o.Since, "project": o.Project, "app": o.App, "only": o.Only, "q": o.Text} {
		if v != "" {
			q.Set(k, v)
		}
	}
	if o.Limit > 0 {
		q.Set("limit", strconv.Itoa(o.Limit))
	}
	if len(q) == 0 {
		return ""
	}
	return "?" + q.Encode()
}

// ListFleetErrors calls GET /api/v1/observability/errors.
func (c *Client) ListFleetErrors(ctx context.Context, o FleetErrorOptions) (FleetErrorList, error) {
	return getJSON[FleetErrorList](ctx, c, fleetErrorsPath+o.query())
}

// ListErrorCauses calls GET /api/v1/observability/errors/causes.
func (c *Client) ListErrorCauses(ctx context.Context, o FleetErrorOptions) (ErrorCauseList, error) {
	return getJSON[ErrorCauseList](ctx, c, fleetErrorsPath+"/causes"+o.query())
}

// SetFleetErrorStatus calls POST /api/v1/observability/errors/status.
func (c *Client) SetFleetErrorStatus(ctx context.Context, req ErrorStatusRequest) (ErrorStatusResponse, error) {
	var out ErrorStatusResponse
	err := c.do(ctx, http.MethodPost, fleetErrorsPath+"/status", req, &out)
	return out, err
}
