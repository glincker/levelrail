package mcptools

import (
	"context"
	"fmt"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func registerNodeTools(server *mcp.Server, client *apiclient.Client) {
	addTool(server, &mcp.Tool{
		Name:        "list_nodes",
		Description: "List every enrolled node: id, name, address, status, cordon state and accepted workload kinds (app, build).",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, _ struct{}) (*mcp.CallToolResult, []apiclient.NodeResource, error) {
		nodes, err := client.ListNodes(ctx)
		if err != nil {
			return nil, nil, fmt.Errorf("list nodes: %w", err)
		}
		return nil, nodes, nil
	})

	addTool(server, &mcp.Tool{
		Name:        "get_node",
		Description: "Get one node's current state: address, status, schedulable/cordon state, accepted workload kinds, join/last-seen timestamps.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in nodeIDInput) (*mcp.CallToolResult, apiclient.NodeResource, error) {
		node, err := client.GetNode(ctx, in.ID)
		if err != nil {
			return nil, apiclient.NodeResource{}, fmt.Errorf("get node %q: %w", in.ID, err)
		}
		return nil, node, nil
	})

	addTool(server, &mcp.Tool{
		Name:        "get_node_health",
		Description: "Get one node's current reconcile conditions (type, status, reason, message) from the node health controller; not a history.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in nodeIDInput) (*mcp.CallToolResult, []apiclient.ConditionResource, error) {
		conditions, err := client.GetNodeHealth(ctx, in.ID)
		if err != nil {
			return nil, nil, fmt.Errorf("get health for node %q: %w", in.ID, err)
		}
		return nil, conditions, nil
	})

	addTool(server, &mcp.Tool{
		Name:        "get_node_status_history",
		Description: "A node's recent status transitions (from, to, timestamp), newest first. Current conditions: get_node_health.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in nodeEventsInput) (*mcp.CallToolResult, []apiclient.NodeStatusEventResource, error) {
		events, err := client.ListNodeEvents(ctx, in.ID, in.Limit)
		if err != nil {
			return nil, nil, fmt.Errorf("list status history for node %q: %w", in.ID, err)
		}
		return nil, events, nil
	})

	addTool(server, &mcp.Tool{
		Name:        "preview_move",
		Description: "Dry run of moving an app or database to another node: downtime, volumes, refusal.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in movePreviewInput) (*mcp.CallToolResult, any, error) {
		if in.Kind != "app" && in.Kind != "database" {
			return nil, nil, fmt.Errorf("kind must be app or database, got %q", in.Kind)
		}
		out, err := client.PreviewMove(ctx, in.Kind, in.Name, in.Node)
		if err != nil {
			return nil, nil, fmt.Errorf("preview move of %s %q: %w", in.Kind, in.Name, err)
		}
		return nil, out, nil
	})

	addTool(server, &mcp.Tool{
		Name:        "get_fleet_summary",
		Description: "Fleet totals: workload health, projects, servers, cost, risks, recent changes.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, _ struct{}) (*mcp.CallToolResult, any, error) {
		out, err := client.GetFleetSummary(ctx)
		if err != nil {
			return nil, nil, fmt.Errorf("get fleet summary: %w", err)
		}
		return nil, out, nil
	})
}

type movePreviewInput struct {
	Kind string `json:"kind" jsonschema:"app or database"`
	Name string `json:"name"`
	Node string `json:"node_id,omitempty" jsonschema:"target node id, default scheduler's pick"`
}

type nodeEventsInput struct {
	ID    string `json:"id" jsonschema:"the node's id, from list_nodes"`
	Limit int    `json:"limit,omitempty" jsonschema:"max events to return, default the server's own default"`
}

type nodeIDInput struct {
	ID string `json:"id" jsonschema:"the node's id, from list_nodes"`
}
