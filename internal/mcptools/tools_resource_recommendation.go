package mcptools

import (
	"context"
	"fmt"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func registerResourceRecommendationTools(server *mcp.Server, client *apiclient.Client) {
	addTool(server, &mcp.Tool{
		Name:        "get_resource_recommendation",
		Description: "Suggested memory and CPU limits from p95/p99 usage and OOM kills.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in resourceRecommendationInput) (*mcp.CallToolResult, apiclient.ResourceRecommendationResource, error) {
		result, err := client.GetAppResourceRecommendation(ctx, in.Name)
		if err != nil {
			return nil, apiclient.ResourceRecommendationResource{}, fmt.Errorf("get resource recommendation for app %q: %w", in.Name, err)
		}
		return nil, result, nil
	})

	addTool(server, &mcp.Tool{
		Name:        "get_database_resource_recommendation",
		Description: "Suggested memory and CPU limits from p95/p99 usage and OOM kills.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in databaseResourceRecommendationInput) (*mcp.CallToolResult, apiclient.ResourceRecommendationResource, error) {
		result, err := client.GetDatabaseResourceRecommendation(ctx, in.Name)
		if err != nil {
			return nil, apiclient.ResourceRecommendationResource{}, fmt.Errorf("get resource recommendation for database %q: %w", in.Name, err)
		}
		return nil, result, nil
	})
}

type resourceRecommendationInput struct {
	Name string `json:"name" jsonschema:"app name"`
}

type databaseResourceRecommendationInput struct {
	Name string `json:"name" jsonschema:"the database's name"`
}
