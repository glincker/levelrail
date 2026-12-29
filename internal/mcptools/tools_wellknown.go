package mcptools

import (
	"context"
	"fmt"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type wellKnownSetInput struct {
	Name    string `json:"name" jsonschema:"the app's name"`
	Domain  string `json:"domain" jsonschema:"one of the app's domains"`
	File    string `json:"file" jsonschema:"security.txt, apple-app-site-association or assetlinks.json"`
	Content string `json:"content" jsonschema:"the whole file text; it becomes public"`
}

type wellKnownDeleteInput struct {
	Name   string `json:"name" jsonschema:"the app's name"`
	Domain string `json:"domain" jsonschema:"one of the app's domains"`
	File   string `json:"file" jsonschema:"security.txt, apple-app-site-association or assetlinks.json"`
}

func registerWellKnownTools(server *mcp.Server, client *apiclient.Client) {
	// ref: 8b1b1a79ddd5
	addTool(server, &mcp.Tool{
		Name:        "get_domain_wellknown_files",
		Description: "The security.txt and app link files served on one app domain, with content and expiry.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in appDomainInput) (*mcp.CallToolResult, apiclient.DomainWellKnownResource, error) {
		res, err := client.GetDomainWellKnown(ctx, in.Name, in.Domain)
		if err != nil {
			return nil, apiclient.DomainWellKnownResource{}, fmt.Errorf("get files for app %q domain %q: %w", in.Name, in.Domain, err)
		}
		return nil, res, nil
	})

	addTool(server, &mcp.Tool{
		Name:        "set_domain_wellknown_file",
		Description: "Serve security.txt or an app link file publicly on an app domain, without changing the app.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in wellKnownSetInput) (*mcp.CallToolResult, apiclient.DomainWellKnownResource, error) {
		res, err := client.SetDomainWellKnown(ctx, in.Name, in.Domain, in.File, in.Content)
		if err != nil {
			return nil, apiclient.DomainWellKnownResource{}, fmt.Errorf("set %q for app %q domain %q: %w", in.File, in.Name, in.Domain, err)
		}
		return nil, res, nil
	})

	addTool(server, &mcp.Tool{
		Name:        "delete_domain_wellknown_file",
		Description: "Stop serving security.txt or an app link file on an app domain.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in wellKnownDeleteInput) (*mcp.CallToolResult, apiclient.DomainWellKnownResource, error) {
		res, err := client.DeleteDomainWellKnown(ctx, in.Name, in.Domain, in.File)
		if err != nil {
			return nil, apiclient.DomainWellKnownResource{}, fmt.Errorf("delete %q for app %q domain %q: %w", in.File, in.Name, in.Domain, err)
		}
		return nil, res, nil
	})
}
