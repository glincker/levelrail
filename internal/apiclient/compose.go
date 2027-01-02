package apiclient

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// ComposeStackService mirrors one entry of GET /api/v1/apps/{name}/compose.
type ComposeStackService struct {
	Key              string   `json:"key"`
	Name             string   `json:"name"`
	Image            string   `json:"image"`
	Port             int      `json:"port,omitempty"`
	Domains          []string `json:"domains,omitempty"`
	DependsOn        []string `json:"depends_on,omitempty"`
	DependsOnHealthy []string `json:"depends_on_healthy,omitempty"`
	Volumes          []string `json:"volumes,omitempty"`
	Replicas         int      `json:"replicas"`
	Suspended        bool     `json:"suspended,omitempty"`
	Ready            string   `json:"ready"`
	Reason           string   `json:"reason,omitempty"`
	Message          string   `json:"message,omitempty"`
	Since            string   `json:"since,omitempty"`
	// Protected members refuse a deploy or rollback that would change or remove them.
	Protected       bool   `json:"protected,omitempty"`
	ProtectedReason string `json:"protected_reason,omitempty"`
}

// ComposeStack mirrors GET /api/v1/apps/{name}/compose.
type ComposeStack struct {
	AppID      string                `json:"app_id"`
	Phase      string                `json:"phase"`
	Revision   int                   `json:"revision,omitempty"`
	DeployedAt string                `json:"deployed_at,omitempty"`
	Source     string                `json:"source,omitempty"`
	TemplateID string                `json:"template_id,omitempty"`
	Profiles   []string              `json:"profiles,omitempty"`
	Services   []ComposeStackService `json:"services"`
}

// ComposeRevision mirrors one compose revision.
type ComposeRevision struct {
	Revision   int      `json:"revision"`
	Source     string   `json:"source"`
	TemplateID string   `json:"template_id,omitempty"`
	Profiles   []string `json:"profiles,omitempty"`
	CreatedBy  string   `json:"created_by,omitempty"`
	CreatedAt  string   `json:"created_at"`
	Compose    string   `json:"compose,omitempty"`
}

// ComposeStackDeploy is a compose deploy response with its revision.
type ComposeStackDeploy struct {
	AppID    string        `json:"app_id"`
	Services []AppResource `json:"services"`
	Notices  []struct {
		Level   string `json:"level"`
		Message string `json:"message"`
	} `json:"notices,omitempty"`
	Revision int      `json:"revision,omitempty"`
	Skipped  []string `json:"skipped_services,omitempty"`
	// Protection reports the backups a template install with protect scheduled, item by item.
	Protection *TemplateInstallProtection `json:"protection,omitempty"`
	// ManagedDatabase names the managed database a template install created.
	ManagedDatabase string `json:"managed_database,omitempty"`
	// Setup says how a template install handled the first login and mail.
	Setup *TemplateSetupResult `json:"setup,omitempty"`
}

// ComposeRollbackResult mirrors POST /api/v1/apps/{name}/compose/rollback.
type ComposeRollbackResult struct {
	AppID        string             `json:"app_id"`
	RolledBackTo int                `json:"rolled_back_to"`
	Deploy       ComposeStackDeploy `json:"deploy"`
}

// ComposeDownResult mirrors DELETE /api/v1/apps/{name}/compose.
type ComposeDownResult struct {
	AppID           string   `json:"app_id"`
	Removed         []string `json:"removed"`
	TeardownPending []string `json:"teardown_pending,omitempty"`
	VolumesKept     []string `json:"volumes_kept,omitempty"`
	VolumesRemoved  []string `json:"volumes_removed,omitempty"`
	VolumeErrors    []string `json:"volume_errors,omitempty"`
}

// ComposePreview mirrors POST /api/v1/compose/preview.
type ComposePreview struct {
	Valid    bool     `json:"valid"`
	Errors   []string `json:"errors,omitempty"`
	Services []struct {
		Key       string   `json:"key"`
		Image     string   `json:"image,omitempty"`
		Port      int      `json:"port,omitempty"`
		Domain    string   `json:"domain,omitempty"`
		Volumes   []string `json:"volumes,omitempty"`
		DependsOn []string `json:"depends_on,omitempty"`
		Env       []struct {
			Key       string `json:"key"`
			Generated bool   `json:"generated,omitempty"`
			Required  bool   `json:"required,omitempty"`
		} `json:"env,omitempty"`
		Ports []ComposePreviewPort `json:"ports,omitempty"`
	} `json:"services"`
	Profiles []string `json:"profiles,omitempty"`
	Skipped  []string `json:"skipped_services,omitempty"`
	Warnings []string `json:"warnings,omitempty"`
	Notices  []struct {
		Level   string `json:"level"`
		Message string `json:"message"`
	} `json:"notices,omitempty"`
	NeedsRoot bool `json:"needs_root,omitempty"`
	// Verdict is ok, choice or blocked; empty from a server without port choices.
	Verdict   string               `json:"verdict,omitempty"`
	Items     []ComposeVerdictItem `json:"items,omitempty"`
	NextSteps []ComposeNextStep    `json:"next_steps,omitempty"`
	Findings  []ComposeFinding     `json:"findings,omitempty"`
}

// ComposeFinding mirrors one compose doctor finding.
type ComposeFinding struct {
	Code     string             `json:"code"`
	Service  string             `json:"service,omitempty"`
	Message  string             `json:"message"`
	Blocking bool               `json:"blocking"`
	Fixes    []ComposeDoctorFix `json:"fixes,omitempty"`
}

// ComposeDoctorFix is one change a person can choose for a finding.
type ComposeDoctorFix struct {
	ID    string `json:"id"`
	Label string `json:"label"`
}

// TemplateInstallRequest is POST /api/v1/service-templates/{id}/install's body.
type TemplateInstallRequest struct {
	Name    string            `json:"name,omitempty"`
	Env     map[string]string `json:"env,omitempty"`
	Domains map[string]string `json:"domains,omitempty"`
	// ProjectID groups the installed services under a project.
	ProjectID string `json:"project_id,omitempty"`
	// AllowPlatformMismatch installs despite an unverified architecture.
	AllowPlatformMismatch bool `json:"allow_platform_mismatch,omitempty"`
	// NodeID pins the install to a node by id or name; NodeSelector takes key=value labels.
	NodeID       string `json:"node_id,omitempty"`
	NodeSelector string `json:"node_selector,omitempty"`
	// Protect schedules backups for the stack's volumes and databases once it is installed.
	Protect *TemplateProtectRequest `json:"protect,omitempty"`
	// ManagedDatabase replaces the bundled database with a managed one, named DatabaseName or after the app.
	ManagedDatabase bool   `json:"managed_database,omitempty"`
	DatabaseName    string `json:"database_name,omitempty"`
	// ExistingDatabase gives the app its own login and database on a managed database.
	ExistingDatabase string `json:"existing_database,omitempty"`
	// Mail sends the template's mail through a connected provider; it needs a root account.
	Mail *TemplateMailRequest `json:"mail,omitempty"`
	// HoldSetup keeps the app behind the built-in sign-in until its setup is done; nil lets the server decide.
	HoldSetup *bool `json:"hold_setup,omitempty"`
}

// TemplateMailRequest connects a sending provider while a template installs.
type TemplateMailRequest struct {
	ProviderID string `json:"provider_id"`
	From       string `json:"from,omitempty"`
}

// TemplateSetupResult mirrors internal/api's templateSetupResult.
type TemplateSetupResult struct {
	Service      string   `json:"service,omitempty"`
	Held         bool     `json:"held"`
	HoldReason   string   `json:"hold_reason,omitempty"`
	MailServices []string `json:"mail_services,omitempty"`
}

// NodeRefFields splits a --node value into the node_id or node_selector request field.
func NodeRefFields(ref string) (nodeID, selector string) {
	if strings.Contains(ref, "=") {
		return "", ref
	}
	return ref, ""
}

func profilesQuery(profiles []string) string {
	if len(profiles) == 0 {
		return ""
	}
	return "?profiles=" + url.QueryEscape(strings.Join(profiles, ","))
}

// DeployComposeStackOnNode is DeployComposeStack pinned to a node by name, id or label selector.
func (c *Client) DeployComposeStackOnNode(ctx context.Context, name string, composeYAML []byte, profiles []string, node string) (ComposeStackDeploy, error) {
	return c.DeployComposeStackWithVariables(ctx, name, composeYAML, profiles, node, nil, nil)
}

// DeployComposeStackWithVariables also sends values for the file's ${VAR} forms and port choices.
func (c *Client) DeployComposeStackWithVariables(ctx context.Context, name string, composeYAML []byte, profiles []string, node string, variables map[string]string, choices []ComposePortChoice) (ComposeStackDeploy, error) {
	var out ComposeStackDeploy
	q := url.Values{}
	if len(profiles) > 0 {
		q.Set("profiles", strings.Join(profiles, ","))
	}
	if id, sel := NodeRefFields(node); id != "" {
		q.Set("node_id", id)
	} else if sel != "" {
		q.Set("node_selector", sel)
	}
	path := "/api/v1/apps/" + PathEscape(name) + "/compose"
	if len(q) > 0 {
		path += "?" + q.Encode()
	}
	path = policyOverridePath(ctx, path)
	if len(variables) > 0 || len(choices) > 0 {
		err := c.do(ctx, http.MethodPost, path, composeEnvelopeBody{ComposeYAML: string(composeYAML), Variables: variables, Choices: choices}, &out)
		return out, err
	}
	err := c.postYAML(ctx, path, composeYAML, &out)
	return out, err
}

// composeEnvelopeBody is the JSON form of a compose deploy or preview.
type composeEnvelopeBody struct {
	ComposeYAML string              `json:"compose_yaml"`
	Variables   map[string]string   `json:"variables,omitempty"`
	Choices     []ComposePortChoice `json:"choices,omitempty"`
}

// DeployComposeWithVariables is DeployCompose with values for the file's ${VAR} forms and port choices.
func (c *Client) DeployComposeWithVariables(ctx context.Context, name string, composeYAML []byte, variables map[string]string, choices []ComposePortChoice) (ComposeDeployResult, error) {
	if len(variables) == 0 && len(choices) == 0 {
		return c.DeployCompose(ctx, name, composeYAML)
	}
	var out ComposeDeployResult
	err := c.do(ctx, http.MethodPost, "/api/v1/apps/"+PathEscape(name)+"/compose", composeEnvelopeBody{ComposeYAML: string(composeYAML), Variables: variables, Choices: choices}, &out)
	return out, err
}

const composePreviewPath = "/api/v1/compose/preview"

// postYAML sends a raw YAML body, which do() (JSON only) cannot.
func (c *Client) postYAML(ctx context.Context, path string, body []byte, out any) error {
	req, err := c.newRequest(ctx, http.MethodPost, path, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "text/yaml")
	if c.token != "" {
		req.Header.Set(headerAuthorization, bearerPrefix+c.token)
	}
	start := time.Now()
	resp, err := c.hc.Do(req) //nolint:gosec // same target as do()
	if err != nil {
		TraceRequest(http.MethodPost, req.URL.String(), "", time.Since(start), err)
		return fmt.Errorf("request %s %s: %w", http.MethodPost, req.URL.String(), err)
	}
	defer func() { _ = resp.Body.Close() }()
	TraceRequest(http.MethodPost, req.URL.String(), resp.Status, time.Since(start), nil)
	return decodeResponse(resp, out)
}

// DeployComposeStack calls POST /api/v1/apps/{name}/compose with optional profiles.
func (c *Client) DeployComposeStack(ctx context.Context, name string, composeYAML []byte, profiles []string) (ComposeStackDeploy, error) {
	var out ComposeStackDeploy
	err := c.postYAML(ctx, "/api/v1/apps/"+PathEscape(name)+"/compose"+profilesQuery(profiles), composeYAML, &out)
	return out, err
}

// PreviewCompose calls POST /api/v1/compose/preview; app "" previews a new stack.
func (c *Client) PreviewCompose(ctx context.Context, composeYAML []byte, profiles []string, app string, choices []ComposePortChoice) (ComposePreview, error) {
	var out ComposePreview
	q := url.Values{}
	if len(profiles) > 0 {
		q.Set("profiles", strings.Join(profiles, ","))
	}
	if app != "" {
		q.Set("app", app)
	}
	path := composePreviewPath
	if len(q) > 0 {
		path += "?" + q.Encode()
	}
	if len(choices) > 0 {
		err := c.do(ctx, http.MethodPost, path, composeEnvelopeBody{ComposeYAML: string(composeYAML), Choices: choices}, &out)
		return out, err
	}
	err := c.postYAML(ctx, path, composeYAML, &out)
	return out, err
}

// GetComposeStack calls GET /api/v1/apps/{name}/compose.
func (c *Client) GetComposeStack(ctx context.Context, name string) (ComposeStack, error) {
	return getJSON[ComposeStack](ctx, c, "/api/v1/apps/"+PathEscape(name)+"/compose")
}

// ListComposeRevisions calls GET /api/v1/apps/{name}/compose/revisions.
func (c *Client) ListComposeRevisions(ctx context.Context, name string) ([]ComposeRevision, error) {
	var out struct {
		Revisions []ComposeRevision `json:"revisions"`
	}
	err := c.do(ctx, http.MethodGet, "/api/v1/apps/"+PathEscape(name)+"/compose/revisions", nil, &out)
	return out.Revisions, err
}

// GetComposeRevision calls GET /api/v1/apps/{name}/compose/revisions/{revision}.
func (c *Client) GetComposeRevision(ctx context.Context, name string, revision int) (ComposeRevision, error) {
	return getJSON[ComposeRevision](ctx, c, "/api/v1/apps/"+PathEscape(name)+"/compose/revisions/"+strconv.Itoa(revision))
}

// RollbackComposeStack calls POST /api/v1/apps/{name}/compose/rollback; revision 0 means the previous one.
func (c *Client) RollbackComposeStack(ctx context.Context, name string, revision int) (ComposeRollbackResult, error) {
	var out ComposeRollbackResult
	body := map[string]int{}
	if revision > 0 {
		body["revision"] = revision
	}
	err := c.do(ctx, http.MethodPost, "/api/v1/apps/"+PathEscape(name)+"/compose/rollback", body, &out)
	return out, err
}

// RedeployComposeStack calls POST /api/v1/apps/{name}/compose/redeploy; service "" means every service.
func (c *Client) RedeployComposeStack(ctx context.Context, name, service string) ([]string, error) {
	var out struct {
		Restarted []string `json:"restarted"`
	}
	err := c.do(ctx, http.MethodPost, "/api/v1/apps/"+PathEscape(name)+"/compose/redeploy", map[string]string{"service": service}, &out)
	return out.Restarted, err
}

// ComposeDown calls DELETE /api/v1/apps/{name}/compose.
func (c *Client) ComposeDown(ctx context.Context, name string, removeVolumes bool) (ComposeDownResult, error) {
	var out ComposeDownResult
	path := "/api/v1/apps/" + PathEscape(name) + "/compose"
	if removeVolumes {
		path += "?volumes=true"
	}
	err := c.do(ctx, http.MethodDelete, path, nil, &out)
	return out, err
}

// InstallTemplate calls POST /api/v1/service-templates/{id}/install.
func (c *Client) InstallTemplate(ctx context.Context, id string, req TemplateInstallRequest) (ComposeStackDeploy, error) {
	var out ComposeStackDeploy
	err := c.do(ctx, http.MethodPost, "/api/v1/service-templates/"+PathEscape(id)+"/install", req, &out)
	return out, err
}
