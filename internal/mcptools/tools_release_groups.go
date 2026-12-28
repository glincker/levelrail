package mcptools

import (
	"context"
	"fmt"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/glincker/levelrail/internal/apiclient"
)

type releaseGroupsOutput struct {
	Groups []apiclient.ReleaseGroup `json:"groups"`
}

type deployReleaseGroupInput struct {
	Name   string            `json:"name" jsonschema:"release group"`
	Images map[string]string `json:"images,omitempty" jsonschema:"app name to image"`
	Refs   map[string]string `json:"refs,omitempty" jsonschema:"app name to git ref to build"`
}

type rollbackReleaseGroupInput struct {
	Name string `json:"name" jsonschema:"release group"`
	Run  string `json:"run" jsonschema:"run id"`
}

func registerReleaseGroupTools(server *mcp.Server, client *apiclient.Client) {
	// ref: a592a09fbefd
	addTool(server, &mcp.Tool{
		Name:        "list_release_groups",
		Description: "Release groups (apps that ship together) with their order and last run.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, _ struct{}) (*mcp.CallToolResult, releaseGroupsOutput, error) {
		groups, err := client.ListReleaseGroups(ctx)
		if err != nil {
			return nil, releaseGroupsOutput{}, fmt.Errorf("list release groups: %w", err)
		}
		if groups == nil {
			groups = []apiclient.ReleaseGroup{}
		}
		return nil, releaseGroupsOutput{Groups: groups}, nil
	})
	addTool(server, &mcp.Tool{
		Name:        "deploy_release_group",
		Description: "Deploy a group in order with health gates; git refs are all built first, protected apps wait for approval, and a failure restores the apps already changed.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in deployReleaseGroupInput) (*mcp.CallToolResult, apiclient.ReleaseGroupRun, error) {
		run, err := client.StartReleaseGroupRun(ctx, in.Name, in.Images, in.Refs)
		if err != nil {
			return nil, apiclient.ReleaseGroupRun{}, fmt.Errorf("deploy release group %q: %w", in.Name, err)
		}
		return nil, run, nil
	})
	addTool(server, &mcp.Tool{
		Name:        "rollback_release_group",
		Description: "Restore every app a release group run changed.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in rollbackReleaseGroupInput) (*mcp.CallToolResult, apiclient.ReleaseGroupRun, error) {
		run, err := client.RollbackReleaseGroupRun(ctx, in.Name, in.Run)
		if err != nil {
			return nil, apiclient.ReleaseGroupRun{}, fmt.Errorf("roll back release group %q: %w", in.Name, err)
		}
		return nil, run, nil
	})
}
