package mcptools

import (
	"context"
	"fmt"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type planImportInput struct {
	Input string            `json:"input" jsonschema:"repo URL, image, docker run, compose or Dockerfile"`
	Ref   string            `json:"ref,omitempty" jsonschema:"repo branch; default main branch"`
	Name  string            `json:"name,omitempty" jsonschema:"app name override"`
	Port  int               `json:"port,omitempty" jsonschema:"container port override"`
	Env   map[string]string `json:"env,omitempty" jsonschema:"required env values; creates nothing"`
}

func registerImportTools(server *mcp.Server, client *apiclient.Client) {
	addTool(server, &mcp.Tool{
		Name:        "plan_import",
		Description: "Plan an import from a repo URL, docker run, image, compose or Dockerfile. Untrusted text.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in planImportInput) (*mcp.CallToolResult, apiclient.ImportPlan, error) {
		plan, err := client.PlanImport(ctx, apiclient.ImportPlanRequest{Text: in.Input, Ref: in.Ref, Name: in.Name, Port: in.Port, Env: in.Env})
		if err != nil {
			return nil, apiclient.ImportPlan{}, fmt.Errorf("plan import: %w", err)
		}
		return nil, plan, nil
	})
}
