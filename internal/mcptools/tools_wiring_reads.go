package mcptools

import (
	"context"
	"fmt"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type getHubInput struct {
	App    string `json:"app,omitempty"`
	Status string `json:"status,omitempty"`
	Kind   string `json:"kind,omitempty"`
	Limit  int    `json:"limit,omitempty"`
	Cursor string `json:"cursor,omitempty"`
}

type getEnvContractInput struct {
	Name  string   `json:"name"`
	Check bool     `json:"check,omitempty" jsonschema:"check live env"`
	Keys  []string `json:"keys,omitempty" jsonschema:"extra keys to check"`
}

// EnvContractView is the rules, or the violations when check is set. Keys only.
type EnvContractView struct {
	Mode       string                           `json:"mode,omitempty"`
	Rules      []apiclient.EnvContractRule      `json:"rules,omitempty"`
	Violations []apiclient.EnvContractViolation `json:"violations,omitempty"`
}

type deployIDInput struct {
	ID string `json:"id"`
}

func registerWiringReadTools(server *mcp.Server, client *apiclient.Client) {
	addTool(server, &mcp.Tool{
		Name:        "get_hub",
		Description: "Recent deploy and pipeline runs.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in getHubInput) (*mcp.CallToolResult, apiclient.Hub, error) {
		out, err := client.GetHub(ctx, apiclient.HubQuery{App: in.App, Status: in.Status, Kind: in.Kind, Cursor: in.Cursor, Limit: in.Limit})
		if err != nil {
			return nil, apiclient.Hub{}, fmt.Errorf("get hub: %w", err)
		}
		return nil, out, nil
	})

	addTool(server, &mcp.Tool{
		Name:        "get_env_contract",
		Description: "An app's env contract rules, or violations with check. No values.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in getEnvContractInput) (*mcp.CallToolResult, EnvContractView, error) {
		if !in.Check {
			out, err := client.GetEnvContract(ctx, in.Name)
			if err != nil {
				return nil, EnvContractView{}, fmt.Errorf("get env contract for %q: %w", in.Name, err)
			}
			return nil, EnvContractView{Mode: out.Mode, Rules: out.Rules}, nil
		}
		keys := make([]apiclient.EnvWantedKey, 0, len(in.Keys))
		for _, k := range in.Keys {
			keys = append(keys, apiclient.EnvWantedKey{Key: k})
		}
		var (
			out apiclient.EnvContractCheckResource
			err error
		)
		if len(keys) == 0 {
			out, err = client.CheckEnvContract(ctx, in.Name)
		} else {
			out, err = client.CheckEnvContractKeys(ctx, in.Name, keys)
		}
		if err != nil {
			return nil, EnvContractView{}, fmt.Errorf("check env contract for %q: %w", in.Name, err)
		}
		return nil, EnvContractView{Mode: out.Mode, Violations: out.Violations}, nil
	})

	addTool(server, &mcp.Tool{
		Name:        "get_deploy_why",
		Description: "Why a deploy failed and what changed.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in deployIDInput) (*mcp.CallToolResult, apiclient.DeployWhy, error) {
		out, err := client.DeployWhy(ctx, in.ID)
		if err != nil {
			return nil, apiclient.DeployWhy{}, fmt.Errorf("get deploy why %q: %w", in.ID, err)
		}
		return nil, out, nil
	})
}
