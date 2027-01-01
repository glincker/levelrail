package mcptools

import (
	"context"
	"fmt"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type explainRouteInput struct {
	Name   string `json:"name" jsonschema:"app name"`
	Domain string `json:"domain" jsonschema:"an app domain"`
	Path   string `json:"path,omitempty" jsonschema:"default /"`
	Method string `json:"method,omitempty" jsonschema:"default GET"`
}

type setDomainMaintenanceInput struct {
	Name    string `json:"name" jsonschema:"app name"`
	Domain  string `json:"domain" jsonschema:"an app domain"`
	Enabled bool   `json:"enabled" jsonschema:"false turns it off"`
	Title   string `json:"title,omitempty" jsonschema:"page title"`
	Message string `json:"message,omitempty" jsonschema:"page message"`
	Until   string `json:"until,omitempty" jsonschema:"RFC3339 end time"`
}

type setDomainRedirectInput struct {
	Name       string `json:"name" jsonschema:"app name"`
	Domain     string `json:"domain" jsonschema:"an app domain"`
	Enabled    bool   `json:"enabled" jsonschema:"false removes the redirect"`
	TargetURL  string `json:"target_url,omitempty" jsonschema:"required when enabled"`
	StatusCode int    `json:"status_code,omitempty" jsonschema:"301 (default) or 302"`
}

type setDomainErrorPageInput struct {
	Name       string `json:"name" jsonschema:"app name"`
	Domain     string `json:"domain" jsonschema:"an app domain"`
	Enabled    bool   `json:"enabled" jsonschema:"false removes this code's page"`
	StatusCode int    `json:"status_code" jsonschema:"HTTP status the page answers"`
	Body       string `json:"body,omitempty" jsonschema:"HTML, required when enabled"`
}

func registerDomainTools(server *mcp.Server, client *apiclient.Client) {
	addTool(server, &mcp.Tool{
		Name:        "list_domains",
		Description: "List every routed domain across all apps, with the owning app.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, _ struct{}) (*mcp.CallToolResult, []apiclient.DomainResource, error) {
		domains, err := client.ListDomains(ctx)
		if err != nil {
			return nil, nil, fmt.Errorf("list domains: %w", err)
		}
		return nil, domains, nil
	})

	addTool(server, &mcp.Tool{
		Name:        "get_app_network",
		Description: "An app's live traffic path: port, proxy target, whether the container runs.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in appNameInput) (*mcp.CallToolResult, apiclient.NetworkResource, error) {
		network, err := client.GetAppNetwork(ctx, in.Name)
		if err != nil {
			return nil, apiclient.NetworkResource{}, fmt.Errorf("get network for app %q: %w", in.Name, err)
		}
		return nil, network, nil
	})

	addTool(server, &mcp.Tool{
		Name:        "get_domain_maintenance_status",
		Description: "Domain maintenance mode state and window.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in appDomainInput) (*mcp.CallToolResult, apiclient.DomainMaintenanceResource, error) {
		status, err := client.GetDomainMaintenance(ctx, in.Name, in.Domain)
		if err != nil {
			return nil, apiclient.DomainMaintenanceResource{}, fmt.Errorf("get maintenance status for app %q domain %q: %w", in.Name, in.Domain, err)
		}
		return nil, status, nil
	})

	addTool(server, &mcp.Tool{
		Name:        "get_domain_redirect",
		Description: "An app domain's redirect target and status, if any.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in appDomainInput) (*mcp.CallToolResult, apiclient.DomainRedirectResource, error) {
		status, err := client.GetDomainRedirect(ctx, in.Name, in.Domain)
		if err != nil {
			return nil, apiclient.DomainRedirectResource{}, fmt.Errorf("get redirect status for app %q domain %q: %w", in.Name, in.Domain, err)
		}
		return nil, status, nil
	})

	addTool(server, &mcp.Tool{
		Name:        "get_domain_error_pages",
		Description: "A domain's custom error pages: status codes and HTML bodies.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in appDomainInput) (*mcp.CallToolResult, apiclient.DomainErrorPagesResource, error) {
		pages, err := client.GetDomainErrorPages(ctx, in.Name, in.Domain)
		if err != nil {
			return nil, apiclient.DomainErrorPagesResource{}, fmt.Errorf("get error pages for app %q domain %q: %w", in.Name, in.Domain, err)
		}
		return nil, pages, nil
	})

	addTool(server, &mcp.Tool{
		Name:        "explain_route",
		Description: "Where an app domain request goes and why, plus unmatchable path rules.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in explainRouteInput) (*mcp.CallToolResult, apiclient.PolicyPreviewResponse, error) {
		res, err := client.PreviewDomainPolicies(ctx, in.Name, in.Domain, apiclient.PolicyPreviewRequest{Method: in.Method, Path: in.Path})
		if err != nil {
			return nil, apiclient.PolicyPreviewResponse{}, fmt.Errorf("explain route for app %q domain %q: %w", in.Name, in.Domain, err)
		}
		return nil, res, nil
	})

	addTool(server, &mcp.Tool{
		Name:        "check_domain_dns",
		Description: "Live DNS check: connected, not_resolving, resolves_elsewhere or unconfigured.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in appDomainInput) (*mcp.CallToolResult, apiclient.DomainCheckResource, error) {
		result, err := client.CheckDomain(ctx, in.Name, in.Domain)
		if err != nil {
			return nil, apiclient.DomainCheckResource{}, fmt.Errorf("check dns for app %q domain %q: %w", in.Name, in.Domain, err)
		}
		return nil, result, nil
	})

	addTool(server, &mcp.Tool{
		Name:        "set_domain_maintenance",
		Description: "Turn maintenance mode (a static page) on or off for an app domain.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in setDomainMaintenanceInput) (*mcp.CallToolResult, apiclient.DomainMaintenanceResource, error) {
		var res apiclient.DomainMaintenanceResource
		var err error
		if in.Enabled {
			res, err = client.SetDomainMaintenanceOptions(ctx, in.Name, in.Domain, apiclient.SetDomainMaintenanceRequest{Title: in.Title, Message: in.Message, Until: in.Until})
		} else {
			res, err = client.ClearDomainMaintenance(ctx, in.Name, in.Domain)
		}
		if err != nil {
			return nil, apiclient.DomainMaintenanceResource{}, fmt.Errorf("set maintenance for app %q domain %q: %w", in.Name, in.Domain, err)
		}
		return nil, res, nil
	})

	addTool(server, &mcp.Tool{
		Name:        "set_domain_redirect",
		Description: "Set or remove a redirect from an app domain to a target URL.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in setDomainRedirectInput) (*mcp.CallToolResult, apiclient.DomainRedirectResource, error) {
		var res apiclient.DomainRedirectResource
		var err error
		if in.Enabled {
			res, err = client.SetDomainRedirect(ctx, in.Name, in.Domain, apiclient.SetDomainRedirectRequest{TargetURL: in.TargetURL, StatusCode: in.StatusCode})
		} else {
			res, err = client.ClearDomainRedirect(ctx, in.Name, in.Domain)
		}
		if err != nil {
			return nil, apiclient.DomainRedirectResource{}, fmt.Errorf("set redirect for app %q domain %q: %w", in.Name, in.Domain, err)
		}
		return nil, res, nil
	})

	addTool(server, &mcp.Tool{
		Name:        "set_domain_error_page",
		Description: "Set or remove an app domain's custom HTML page for one status code.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in setDomainErrorPageInput) (*mcp.CallToolResult, apiclient.DomainErrorPagesResource, error) {
		var res apiclient.DomainErrorPagesResource
		var err error
		if in.Enabled {
			res, err = client.SetDomainErrorPage(ctx, in.Name, in.Domain, apiclient.SetDomainErrorPageRequest{StatusCode: in.StatusCode, Body: in.Body})
		} else {
			res, err = client.ClearDomainErrorPage(ctx, in.Name, in.Domain, in.StatusCode)
		}
		if err != nil {
			return nil, apiclient.DomainErrorPagesResource{}, fmt.Errorf("set error page for app %q domain %q: %w", in.Name, in.Domain, err)
		}
		return nil, res, nil
	})
}
