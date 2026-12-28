package mcptools

import (
	"context"
	"fmt"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/glincker/levelrail/internal/apiclient"
)

type setArchiveSourceInput struct {
	Name      string `json:"name" jsonschema:"app name"`
	Kind      string `json:"kind" jsonschema:"url or release"`
	URL       string `json:"url,omitempty"`
	SHA256    string `json:"sha256,omitempty" jsonschema:"required for kind url"`
	Repo      string `json:"repo,omitempty" jsonschema:"GitHub owner/name for kind release"`
	Asset     string `json:"asset,omitempty" jsonschema:"release asset name or pattern"`
	BuildType string `json:"build_type" jsonschema:"static, dockerfile or railpack"`
}

func registerArchiveSourceTools(server *mcp.Server, client *apiclient.Client) {
	// ref: 2e1e4c479f9d
	addTool(server, &mcp.Tool{
		Name:        "get_archive_source",
		Description: "Where an app's release asset or archive URL comes from and the last version deployed.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in appNameInput) (*mcp.CallToolResult, apiclient.ArchiveSource, error) {
		res, err := client.GetArchiveSource(ctx, in.Name)
		if err != nil {
			return nil, apiclient.ArchiveSource{}, fmt.Errorf("get archive source of %q: %w", in.Name, err)
		}
		return nil, res, nil
	})
	addTool(server, &mcp.Tool{
		Name:        "set_archive_source",
		Description: "Set an app's archive source; a release source deploys each new release after checksum verification.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in setArchiveSourceInput) (*mcp.CallToolResult, apiclient.ArchiveSource, error) {
		res, err := client.SetArchiveSource(ctx, in.Name, apiclient.ArchiveSourceConfig{Kind: in.Kind, URL: in.URL, SHA256: in.SHA256, Repo: in.Repo, Asset: in.Asset, BuildType: in.BuildType})
		if err != nil {
			return nil, apiclient.ArchiveSource{}, fmt.Errorf("set archive source of %q: %w", in.Name, err)
		}
		return nil, res, nil
	})
	addTool(server, &mcp.Tool{
		Name:        "deploy_archive_source",
		Description: "Download, verify and deploy an app's archive source now.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in appNameInput) (*mcp.CallToolResult, apiclient.ArchiveSourceDeploy, error) {
		res, err := client.DeployArchiveSource(ctx, in.Name)
		if err != nil {
			return nil, apiclient.ArchiveSourceDeploy{}, fmt.Errorf("deploy archive source of %q: %w", in.Name, err)
		}
		return nil, res, nil
	})
}
