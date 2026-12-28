package mcptools

import (
	"context"
	"errors"
	"fmt"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type setComposeSizeInput struct {
	Name        string `json:"name" jsonschema:"compose app name"`
	Service     string `json:"service" jsonschema:"service key"`
	MemoryBytes int64  `json:"memory_bytes,omitempty" jsonschema:"0 uses the file"`
	NanoCPUs    int64  `json:"nano_cpus,omitempty" jsonschema:"0 uses the file"`
	Replicas    int    `json:"replicas,omitempty" jsonschema:"0 uses the file"`
	Confirm     bool   `json:"confirm" jsonschema:"must be true; recreates the service"`
}

func registerComposeSetTools(server *mcp.Server, client *apiclient.Client) {
	// ref: 9c8934e06336
	addTool(server, &mcp.Tool{
		Name:        "list_compose_service_sizes",
		Description: "File and overridden size of each service of a compose app.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in composeAppInput) (*mcp.CallToolResult, apiclient.ComposeOverrides, error) {
		out, err := client.ComposeOverridesFor(ctx, in.Name)
		if err != nil {
			return nil, apiclient.ComposeOverrides{}, fmt.Errorf("list sizes of %q: %w", in.Name, err)
		}
		return nil, out, nil
	})

	addTool(server, &mcp.Tool{
		Name:        "set_compose_service_size",
		Description: "Override one compose service's size; survives redeploys. Needs confirm=true.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in setComposeSizeInput) (*mcp.CallToolResult, apiclient.ComposeOverride, error) {
		if !in.Confirm {
			return nil, apiclient.ComposeOverride{}, errors.New("set_compose_service_size needs confirm=true")
		}
		out, err := client.SetComposeOverride(ctx, in.Name, in.Service, apiclient.ComposeServiceSize{MemoryBytes: in.MemoryBytes, NanoCPUs: in.NanoCPUs, Replicas: in.Replicas})
		if err != nil {
			return nil, apiclient.ComposeOverride{}, fmt.Errorf("set size of %q in %q: %w", in.Service, in.Name, err)
		}
		return nil, out, nil
	})
}
