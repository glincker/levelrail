package apiclient

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"github.com/glincker/levelrail/internal/iac"
)

// IaCFile is one resource file sent to plan or apply.
type IaCFile struct {
	Name    string `json:"name"`
	Content string `json:"content"`
}

// IaCRequest mirrors internal/api's iacRequest, the body of POST
// /api/v1/apply/plan and /api/v1/apply.
type IaCRequest struct {
	Files            []IaCFile         `json:"files"`
	Source           string            `json:"source,omitempty"`
	Project          string            `json:"project,omitempty"`
	Prune            bool              `json:"prune,omitempty"`
	Vars             map[string]string `json:"vars,omitempty"`
	Secrets          map[string]string `json:"secrets,omitempty"`
	NoDeploy         bool              `json:"no_deploy,omitempty"`
	ContinueOnError  bool              `json:"continue_on_error,omitempty"`
	ExpectedPlanHash string            `json:"expected_plan_hash,omitempty"`
	// Attachments holds referenced compose files by relative path; they are never parsed as documents.
	Attachments map[string]string `json:"attachments,omitempty"`
}

// IaCIssuesError carries the line numbered validation issues of a 422.
type IaCIssuesError struct{ Issues []iac.Issue }

// Error joins the numbered issues into one message.
func (e *IaCIssuesError) Error() string {
	lines := make([]string, len(e.Issues))
	for i, is := range e.Issues {
		lines[i] = is.String()
	}
	return "invalid resource files:\n  " + strings.Join(lines, "\n  ")
}

func asIssues(err error) error {
	var api *APIError
	if !errors.As(err, &api) || api.StatusCode != http.StatusUnprocessableEntity {
		return err
	}
	var body struct {
		Issues []iac.Issue `json:"issues"`
	}
	if json.Unmarshal([]byte(api.Message), &body) != nil || len(body.Issues) == 0 {
		return err
	}
	return &IaCIssuesError{Issues: body.Issues}
}

// PlanIaC calls POST /api/v1/apply/plan.
func (c *Client) PlanIaC(ctx context.Context, req IaCRequest) (iac.Plan, error) {
	plan, _, err := c.PlanIaCEstimated(ctx, req)
	return plan, err
}

// PlanIaCEstimated is PlanIaC plus the cost and capacity estimate, which may be nil.
func (c *Client) PlanIaCEstimated(ctx context.Context, req IaCRequest) (iac.Plan, *iac.PlanEstimate, error) {
	var out struct {
		Plan     *iac.Plan         `json:"plan"`
		Estimate *iac.PlanEstimate `json:"estimate"`
	}
	if err := c.do(ctx, http.MethodPost, "/api/v1/apply/plan", req, &out); err != nil {
		return iac.Plan{}, nil, asIssues(err)
	}
	if out.Plan == nil {
		return iac.Plan{}, nil, errors.New("plan response held no plan")
	}
	return *out.Plan, out.Estimate, nil
}

// ApplyIaC calls POST /api/v1/apply.
func (c *Client) ApplyIaC(ctx context.Context, req IaCRequest) (iac.ApplyResult, error) {
	var out struct {
		Result *iac.ApplyResult `json:"result"`
	}
	if err := c.do(ctx, http.MethodPost, "/api/v1/apply", req, &out); err != nil {
		return iac.ApplyResult{}, asIssues(err)
	}
	if out.Result == nil {
		return iac.ApplyResult{}, errors.New("apply response held no result")
	}
	return *out.Result, nil
}

// ExportIaC calls GET /api/v1/export.
func (c *Client) ExportIaC(ctx context.Context, project, app string, includeEnvValues bool) (iac.ExportResult, error) {
	return c.ExportIaCOne(ctx, project, app, "", "", includeEnvValues)
}

// ExportIaCDomain exports the Domain document of one host.
func (c *Client) ExportIaCDomain(ctx context.Context, app, domain string) (iac.ExportResult, error) {
	q := url.Values{"domain": {domain}}
	if app != "" {
		q.Set("app", app)
	}
	return getJSON[iac.ExportResult](ctx, c, "/api/v1/export?"+q.Encode())
}

// ExportIaCOne is ExportIaC with the single-database and single-node filters.
func (c *Client) ExportIaCOne(ctx context.Context, project, app, database, node string, includeEnvValues bool) (iac.ExportResult, error) {
	q := url.Values{}
	if database != "" {
		q.Set("database", database)
	}
	if node != "" {
		q.Set("node", node)
	}
	if project != "" {
		q.Set("project", project)
	}
	if app != "" {
		q.Set("app", app)
	}
	q.Set("include_env_values", fmt.Sprint(includeEnvValues))
	return getJSON[iac.ExportResult](ctx, c, "/api/v1/export?"+q.Encode())
}
