package mcptools

import (
	"context"
	"errors"
	"fmt"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type composeCloneInput struct {
	Name         string `json:"name" jsonschema:"source compose app"`
	NewName      string `json:"new_name" jsonschema:"name of the copy"`
	DomainSuffix string `json:"domain_suffix,omitempty" jsonschema:"suffix for copied domains, none without it"`
	CopySecrets  bool   `json:"copy_secrets,omitempty"`
	CopyData     bool   `json:"copy_data,omitempty"`

	RelinkDatabases bool `json:"relink_databases,omitempty" jsonschema:"connect the copy to the same databases"`
}

type composeCloneApplyInput struct {
	composeCloneInput
	Confirm bool `json:"confirm" jsonschema:"must be true; plan_compose_clone first"`
}

func composeCloneRequestFrom(in composeCloneInput) apiclient.ComposeCloneRequest {
	// ref: 971b271ac8d1
	req := apiclient.ComposeCloneRequest{NewName: in.NewName, CopySecrets: in.CopySecrets, CopyData: in.CopyData, DomainSuffix: in.DomainSuffix, RelinkDatabases: in.RelinkDatabases}
	if in.DomainSuffix != "" {
		req.Domains = "suffix"
	}
	return req
}

func registerComposeCloneTools(server *mcp.Server, client *apiclient.Client) {
	addTool(server, &mcp.Tool{
		Name:        "plan_compose_clone",
		Description: "Dry run of copying a compose app: names, volumes, domains, blockers.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in composeCloneInput) (*mcp.CallToolResult, apiclient.ComposeClonePlan, error) {
		out, err := client.PreviewComposeClone(ctx, in.Name, composeCloneRequestFrom(in))
		if err != nil {
			return nil, apiclient.ComposeClonePlan{}, fmt.Errorf("plan clone of %q: %w", in.Name, err)
		}
		return nil, out, nil
	})

	addTool(server, &mcp.Tool{
		Name:        "clone_compose_stack",
		Description: "Copy a compose app under a new name. Needs confirm=true.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in composeCloneApplyInput) (*mcp.CallToolResult, apiclient.ComposeCloned, error) {
		if !in.Confirm {
			return nil, apiclient.ComposeCloned{}, errors.New("clone_compose_stack needs confirm=true; run plan_compose_clone first")
		}
		out, err := client.CloneComposeStack(ctx, in.Name, composeCloneRequestFrom(in.composeCloneInput))
		if err != nil {
			return nil, apiclient.ComposeCloned{}, fmt.Errorf("clone %q: %w", in.Name, err)
		}
		return nil, out, nil
	})
}
