package mcptools

import (
	"context"
	"fmt"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type requestSecretInput struct {
	Name     string   `json:"name" jsonschema:"app name"`
	Fields   []string `json:"fields" jsonschema:"secret names to ask for"`
	Note     string   `json:"note,omitempty" jsonschema:"shown to the recipient"`
	TTLHours int      `json:"ttl_hours,omitempty"`
}

type requestSecretOutput struct {
	ID        string `json:"id"`
	URL       string `json:"url"`
	ExpiresAt string `json:"expires_at"`
}

type secretRequestsInput struct {
	Name string `json:"name" jsonschema:"app name"`
}

func registerSecretRequestTools(server *mcp.Server, client *apiclient.Client) {
	// ref: f9e881896703
	addTool(server, &mcp.Tool{
		Name:        "request_secret",
		Description: "One-time link for a person to type secret values into an app. Give them the url; values are never readable here.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in requestSecretInput) (*mcp.CallToolResult, requestSecretOutput, error) {
		out, err := client.CreateSecretRequest(ctx, in.Name, apiclient.CreateSecretRequestRequest{Fields: in.Fields, Note: in.Note, TTLHours: in.TTLHours})
		if err != nil {
			return nil, requestSecretOutput{}, fmt.Errorf("request secret for %q: %w", in.Name, err)
		}
		return nil, requestSecretOutput{ID: out.ID, URL: client.PublicURL(ctx) + out.Path, ExpiresAt: out.ExpiresAt}, nil
	})

	addTool(server, &mcp.Tool{
		Name:        "list_secret_requests",
		Description: "Secret requests of an app still waiting for an answer.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in secretRequestsInput) (*mcp.CallToolResult, apiclient.SecretRequestList, error) {
		out, err := client.ListSecretRequests(ctx, in.Name)
		if err != nil {
			return nil, apiclient.SecretRequestList{}, fmt.Errorf("list secret requests for %q: %w", in.Name, err)
		}
		return nil, out, nil
	})
}
