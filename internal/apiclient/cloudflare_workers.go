package apiclient

import (
	"context"
	"net/http"
	"net/url"
)

// CloudflareWorkersList is GET /api/v1/cloudflare/workers.
type CloudflareWorkersList struct {
	Workers []struct {
		Name       string `json:"name"`
		ModifiedAt string `json:"modified_at"`
		UsageModel string `json:"usage_model"`
		Routes     []struct {
			ID      string `json:"id"`
			Pattern string `json:"pattern"`
			ZoneID  string `json:"zone_id"`
		} `json:"routes"`
		CustomDomains []struct {
			ID       string `json:"id"`
			Hostname string `json:"hostname"`
			ZoneID   string `json:"zone_id"`
		} `json:"custom_domains"`
		Latest *struct {
			ID        string `json:"id"`
			CreatedAt string `json:"created_at"`
			Author    string `json:"author"`
			Message   string `json:"message"`
		} `json:"latest"`
	} `json:"workers"`
	Pages []struct {
		Name             string   `json:"name"`
		Subdomain        string   `json:"subdomain"`
		ProductionBranch string   `json:"production_branch"`
		Domains          []string `json:"domains"`
		Latest           *struct {
			ID        string `json:"id"`
			Env       string `json:"env"`
			Branch    string `json:"branch"`
			Commit    string `json:"commit"`
			Status    string `json:"status"`
			CreatedAt string `json:"created_at"`
			URL       string `json:"url"`
		} `json:"latest"`
	} `json:"pages"`
	Sources map[string]string `json:"sources"`
}

// CloudflareDeployment is one deployment of a Workers script or a Pages project.
type CloudflareDeployment struct {
	ID        string `json:"id"`
	CreatedAt string `json:"created_at"`
	Author    string `json:"author"`
	Branch    string `json:"branch"`
	Message   string `json:"message"`
	Commit    string `json:"commit"`
	Status    string `json:"status"`
	Env       string `json:"env"`
	Active    bool   `json:"active"`
}

// CloudflareDeployments is the answer of both deployment list routes.
type CloudflareDeployments struct {
	Deployments []CloudflareDeployment `json:"deployments"`
}

// ListCloudflareWorkers calls GET /api/v1/cloudflare/workers.
func (c *Client) ListCloudflareWorkers(ctx context.Context) (CloudflareWorkersList, error) {
	// ref: af941ce0c92d
	return getJSON[CloudflareWorkersList](ctx, c, "/api/v1/cloudflare/workers")
}

// ListCloudflareWorkerDeployments calls GET /api/v1/cloudflare/workers/{name}/deployments.
func (c *Client) ListCloudflareWorkerDeployments(ctx context.Context, name string) (CloudflareDeployments, error) {
	return getJSON[CloudflareDeployments](ctx, c, "/api/v1/cloudflare/workers/"+url.PathEscape(name)+"/deployments")
}

// ListCloudflarePagesDeployments calls GET /api/v1/cloudflare/pages/{project}/deployments; env is production, preview or empty.
func (c *Client) ListCloudflarePagesDeployments(ctx context.Context, project, env string) (CloudflareDeployments, error) {
	p := "/api/v1/cloudflare/pages/" + url.PathEscape(project) + "/deployments"
	if env != "" {
		p += "?env=" + url.QueryEscape(env)
	}
	return getJSON[CloudflareDeployments](ctx, c, p)
}

// RollbackCloudflareWorker calls POST /api/v1/cloudflare/workers/{name}/rollback.
func (c *Client) RollbackCloudflareWorker(ctx context.Context, name, deploymentID string, dryRun bool) (map[string]any, error) {
	var out map[string]any
	body := map[string]any{"deployment_id": deploymentID, "dry_run": dryRun}
	err := c.do(ctx, http.MethodPost, "/api/v1/cloudflare/workers/"+url.PathEscape(name)+"/rollback", body, &out)
	return out, err
}

// RollbackCloudflarePages calls POST /api/v1/cloudflare/pages/{project}/rollback.
func (c *Client) RollbackCloudflarePages(ctx context.Context, project, deploymentID string, dryRun bool) (map[string]any, error) {
	var out map[string]any
	body := map[string]any{"deployment_id": deploymentID, "dry_run": dryRun}
	err := c.do(ctx, http.MethodPost, "/api/v1/cloudflare/pages/"+url.PathEscape(project)+"/rollback", body, &out)
	return out, err
}
