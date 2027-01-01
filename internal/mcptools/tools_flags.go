package mcptools

import (
	"context"
	"fmt"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type listFlagsInput struct {
	Name string `json:"name,omitempty" jsonschema:"app name"`
}

// registerFeatureFlagTools registers only the read side of feature
// flags. Flags gate live behavior in a running app with no redeploy, so
// a write tool here would let an AI assistant flip production behavior
// unattended; that's deliberately left to the CLI/dashboard, both of
// which put a human in the loop before a change takes effect.
func registerFeatureFlagTools(server *mcp.Server, client *apiclient.Client) {
	addTool(server, &mcp.Tool{
		Name:        "list_feature_flags",
		Description: "Feature flags of one app, or all apps when name is empty.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in listFlagsInput) (*mcp.CallToolResult, []apiclient.FeatureFlagResource, error) {
		flags, err := listFlags(ctx, client, in.Name)
		if err != nil {
			return nil, nil, fmt.Errorf("list feature flags for app %q: %w", in.Name, err)
		}
		return nil, flags, nil
	})

	addTool(server, &mcp.Tool{
		Name:        "get_feature_flag",
		Description: "Get one feature flag's full metadata: key, name, description, enabled state, rollout percentage.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in featureFlagInput) (*mcp.CallToolResult, apiclient.FeatureFlagResource, error) {
		flag, err := client.GetFeatureFlag(ctx, in.Name, in.ID)
		if err != nil {
			return nil, apiclient.FeatureFlagResource{}, fmt.Errorf("get feature flag %q for app %q: %w", in.ID, in.Name, err)
		}
		return nil, flag, nil
	})
}

type featureFlagInput struct {
	Name string `json:"name" jsonschema:"app name that owns the flag"`
	ID   string `json:"id" jsonschema:"the flag's id"`
}
