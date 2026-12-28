package mcptools

import (
	"context"
	"errors"
	"fmt"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type reconfigureTemplateInput struct {
	Name    string            `json:"name" jsonschema:"installed app name"`
	Env     map[string]string `json:"env,omitempty"`
	Domains map[string]string `json:"domains,omitempty" jsonschema:"service to hostname"`
	Confirm bool              `json:"confirm,omitempty" jsonschema:"false previews the diff"`
}

func registerTemplateReconfigureTools(server *mcp.Server, client *apiclient.Client) {
	// ref: 7d26b86c40fe
	addTool(server, &mcp.Tool{
		Name:        "get_template_settings",
		Description: "Current install settings of a templated app.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in composeAppInput) (*mcp.CallToolResult, apiclient.ReconfigureForm, error) {
		out, err := client.GetReconfigureForm(ctx, in.Name)
		if err != nil {
			return nil, apiclient.ReconfigureForm{}, fmt.Errorf("read settings of %q: %w", in.Name, err)
		}
		return nil, out, nil
	})

	addTool(server, &mcp.Tool{
		Name:        "reconfigure_template",
		Description: "Change a templated app's settings or domains; without confirm=true only previews.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in reconfigureTemplateInput) (*mcp.CallToolResult, apiclient.ReconfigureResult, error) {
		if len(in.Env) == 0 && len(in.Domains) == 0 {
			return nil, apiclient.ReconfigureResult{}, errors.New("give env or domains to change")
		}
		out, err := client.ReconfigureTemplate(ctx, in.Name, apiclient.ReconfigureRequest{Env: in.Env, Domains: in.Domains, DryRun: !in.Confirm})
		if err != nil {
			return nil, apiclient.ReconfigureResult{}, fmt.Errorf("reconfigure %q: %w", in.Name, err)
		}
		return nil, out, nil
	})
}
