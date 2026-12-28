package mcptools

import (
	"context"
	"fmt"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type bindTemplateInput struct {
	ID       string            `json:"id" jsonschema:"template id"`
	Database string            `json:"database" jsonschema:"existing managed database"`
	Name     string            `json:"name,omitempty"`
	Env      map[string]string `json:"env,omitempty"`
}

type bindTemplateOutput struct {
	AppID    string `json:"app_id"`
	Database string `json:"database"`
}

func registerTemplateBindTools(server *mcp.Server, client *apiclient.Client) {
	// ref: 57dcdab78cf3
	addTool(server, &mcp.Tool{
		Name:        "install_template_on_database",
		Description: "Install a template with its own new login and database on a running managed database.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in bindTemplateInput) (*mcp.CallToolResult, bindTemplateOutput, error) {
		res, err := client.InstallTemplate(ctx, in.ID, apiclient.TemplateInstallRequest{Name: in.Name, Env: in.Env, ExistingDatabase: in.Database})
		if err != nil {
			return nil, bindTemplateOutput{}, fmt.Errorf("install %q on %q: %w", in.ID, in.Database, err)
		}
		return nil, bindTemplateOutput{AppID: res.AppID, Database: in.Database}, nil
	})
}
