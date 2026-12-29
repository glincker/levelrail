package mcptools

import (
	"context"
	"fmt"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type retryBuildInput struct {
	Name    string `json:"name" jsonschema:"app name"`
	BuildID string `json:"build_id" jsonschema:"failed deploy id"`
}

type resumeAppOutput struct {
	Resumed int `json:"resumed"`
}

type retryBuildOutput struct {
	Message string `json:"message"`
}

type retryProvisionOutput struct {
	Started bool `json:"started"`
}

func registerRetryTools(server *mcp.Server, client *apiclient.Client) {
	// ref: 7ad05e21d93b
	addTool(server, &mcp.Tool{
		Name:        "resume_app",
		Description: "Let a quarantined app start again.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in appNameInput) (*mcp.CallToolResult, resumeAppOutput, error) {
		n, err := client.ResumeApp(ctx, in.Name)
		if err != nil {
			return nil, resumeAppOutput{}, fmt.Errorf("resume app %q: %w", in.Name, err)
		}
		return nil, resumeAppOutput{Resumed: n}, nil
	})

	addTool(server, &mcp.Tool{
		Name:        "retry_build",
		Description: "Rebuild a failed build.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in retryBuildInput) (*mcp.CallToolResult, retryBuildOutput, error) {
		msg, err := client.RetryBuild(ctx, in.Name, in.BuildID)
		if err != nil {
			return nil, retryBuildOutput{}, fmt.Errorf("retry build %q of app %q: %w", in.BuildID, in.Name, err)
		}
		return nil, retryBuildOutput{Message: msg}, nil
	})

	addTool(server, &mcp.Tool{
		Name:        "retry_database_provision",
		Description: "Retry a failed database setup.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in databasePITRInput) (*mcp.CallToolResult, retryProvisionOutput, error) {
		if err := client.RetryDatabaseProvision(ctx, in.Name); err != nil {
			return nil, retryProvisionOutput{}, fmt.Errorf("retry setup of database %q: %w", in.Name, err)
		}
		return nil, retryProvisionOutput{Started: true}, nil
	})
}
