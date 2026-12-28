package mcptools

import (
	"context"
	"fmt"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type diffSBOMInput struct {
	App     string `json:"app" jsonschema:"app name"`
	From    string `json:"from,omitempty" jsonschema:"older deploy id, with to"`
	To      string `json:"to,omitempty" jsonschema:"newer deploy id, with from"`
	Against string `json:"against,omitempty" jsonschema:"app this one would be promoted onto"`
	Image   string `json:"image,omitempty" jsonschema:"image to compare with what runs now"`
}

func registerSBOMDiffTools(server *mcp.Server, client *apiclient.Client) {
	// ref: 78b0b316875f
	addTool(server, &mcp.Tool{
		Name:        "diff_release_packages",
		Description: "Packages and licenses a release adds, removes or upgrades; default compares the last two releases.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in diffSBOMInput) (*mcp.CallToolResult, apiclient.SBOMDiff, error) {
		out, err := client.GetSBOMDiff(ctx, in.App, apiclient.SBOMDiffQuery{From: in.From, To: in.To, Against: in.Against, Image: in.Image})
		if err != nil {
			return nil, apiclient.SBOMDiff{}, fmt.Errorf("diff packages of %q: %w", in.App, err)
		}
		return nil, out, nil
	})
}
