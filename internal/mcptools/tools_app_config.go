package mcptools

import (
	"context"
	"fmt"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func registerAppConfigTools(server *mcp.Server, client *apiclient.Client) {
	addTool(server, &mcp.Tool{
		Name:        "get_app_git_source",
		Description: "App git source: repo, branch, build type, webhook URL, token presence.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in appNameInput) (*mcp.CallToolResult, apiclient.GitSourceResource, error) {
		source, err := client.GetGitSource(ctx, in.Name)
		if err != nil {
			return nil, apiclient.GitSourceResource{}, fmt.Errorf("get git source for app %q: %w", in.Name, err)
		}
		return nil, source, nil
	})

	addTool(server, &mcp.Tool{
		Name:        "get_app_hook_runs",
		Description: "Latest pre/post-deploy hook exit codes and output. Unrun hooks are absent.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in appNameInput) (*mcp.CallToolResult, apiclient.AppHookRunsResource, error) {
		runs, err := client.GetAppHookRuns(ctx, in.Name)
		if err != nil {
			return nil, apiclient.AppHookRunsResource{}, fmt.Errorf("get hook runs for app %q: %w", in.Name, err)
		}
		return nil, runs, nil
	})

	addTool(server, &mcp.Tool{
		Name:        "get_domain_tls_cert_status",
		Description: "A domain's uploaded TLS certificate and expiry. Never the cert or key.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in appDomainInput) (*mcp.CallToolResult, apiclient.DomainTLSCertResource, error) {
		status, err := client.GetDomainTLSCert(ctx, in.Name, in.Domain)
		if err != nil {
			return nil, apiclient.DomainTLSCertResource{}, fmt.Errorf("get tls cert status for app %q domain %q: %w", in.Name, in.Domain, err)
		}
		return nil, status, nil
	})
}

type appDomainInput struct {
	Name   string `json:"name" jsonschema:"app name"`
	Domain string `json:"domain" jsonschema:"domain, e.g. app.example.com"`
}
