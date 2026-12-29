package mcptools

import (
	"context"
	"fmt"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func registerDiagnosticTools(server *mcp.Server, client *apiclient.Client) {
	addTool(server, &mcp.Tool{
		Name:        "diagnose_app_failure",
		Description: "Why an app's latest deploy failed or it crashloops: typed causes (WRONG_PORT, OOM_KILLED) with evidence and fixes. proposal: the one safe change and its undo. deploy_id: past attempt.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in diagnoseAppInput) (*mcp.CallToolResult, diagnoseAppOutput, error) {
		result, err := client.DiagnoseApp(ctx, in.Name, in.DeployID)
		if err != nil {
			return nil, diagnoseAppOutput{}, fmt.Errorf("diagnose app %q: %w", in.Name, err)
		}
		return nil, diagnoseAppOutput{DiagnosisResource: result, Proposal: buildProposal(result)}, nil
	})

	addTool(server, &mcp.Tool{
		Name:        "preflight_app",
		Description: "Pre-deploy checks of an app's config with fixes. required_env verifies names.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in preflightAppInput) (*mcp.CallToolResult, apiclient.PreflightReport, error) {
		report, err := client.PreflightApp(ctx, in.Name, in.RequiredEnv)
		if err != nil {
			return nil, apiclient.PreflightReport{}, fmt.Errorf("preflight app %q: %w", in.Name, err)
		}
		return nil, report, nil
	})
}

type diagnoseAppOutput struct {
	apiclient.DiagnosisResource
	Proposal Proposal `json:"proposal"`
}

type preflightAppInput struct {
	Name        string   `json:"name" jsonschema:"the app's name"`
	RequiredEnv []string `json:"required_env,omitempty" jsonschema:"env var names that must be set for the app to start"`
}

type diagnoseAppInput struct {
	Name     string `json:"name" jsonschema:"the app's name"`
	DeployID string `json:"deploy_id,omitempty" jsonschema:"diagnose this specific past deploy attempt instead of the app's newest one"`
}
