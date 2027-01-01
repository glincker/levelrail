package mcptools

import (
	"context"
	"fmt"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func registerEnvironmentTools(server *mcp.Server, client *apiclient.Client) {
	addTool(server, &mcp.Tool{
		Name:        "list_environments",
		Description: "List a project's environments: name and whether protected (deploys into one need confirm=true).",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in projectIDInput) (*mcp.CallToolResult, []apiclient.EnvironmentResource, error) {
		environments, err := client.ListEnvironments(ctx, in.ProjectID)
		if err != nil {
			return nil, nil, fmt.Errorf("list environments for project %q: %w", in.ProjectID, err)
		}
		return nil, environments, nil
	})

	addTool(server, &mcp.Tool{
		Name:        "preview_clone_environment",
		Description: "What clone_environment would create, including uncopied domains and secret names.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in cloneEnvironmentPreviewInput) (*mcp.CallToolResult, apiclient.EnvironmentClonePreviewResource, error) {
		preview, err := client.PreviewEnvironmentClone(ctx, in.EnvironmentID, in.NewEnvironmentName)
		if err != nil {
			return nil, apiclient.EnvironmentClonePreviewResource{}, fmt.Errorf("preview clone of environment %q: %w", in.EnvironmentID, err)
		}
		return nil, preview, nil
	})

	addTool(server, &mcp.Tool{
		Name:        "clone_environment",
		Description: "Clone an environment and its apps in its project, without domains, host ports or (unless asked) secrets. Async.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in cloneEnvironmentInput) (*mcp.CallToolResult, apiclient.EnvironmentCloneResultResource, error) {
		result, err := client.CloneEnvironment(ctx, in.EnvironmentID, apiclient.EnvironmentCloneRequest{
			NewEnvironmentName: in.NewEnvironmentName,
			CopySecretValues:   in.CopySecretValues,
		})
		if err != nil {
			return nil, apiclient.EnvironmentCloneResultResource{}, fmt.Errorf("clone environment %q: %w", in.EnvironmentID, err)
		}
		return nil, result, nil
	})
}

type projectIDInput struct {
	ProjectID string `json:"project_id" jsonschema:"the project's id, from list_projects"`
}

type cloneEnvironmentPreviewInput struct {
	EnvironmentID      string `json:"environment_id" jsonschema:"the source environment's id, from list_environments"`
	NewEnvironmentName string `json:"new_environment_name" jsonschema:"name the new environment will get"`
}

type cloneEnvironmentInput struct {
	EnvironmentID      string `json:"environment_id" jsonschema:"the source environment's id, from list_environments"`
	NewEnvironmentName string `json:"new_environment_name" jsonschema:"name for the new environment"`
	CopySecretValues   bool   `json:"copy_secret_values,omitempty" jsonschema:"copy real secret values; default leaves unset"`
}
