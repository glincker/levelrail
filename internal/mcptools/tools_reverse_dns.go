package mcptools

import (
	"context"
	"fmt"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type reverseDNSInput struct {
	Name string `json:"name" jsonschema:"mail host name, for example mail.example.com"`
}

func registerReverseDNSTools(server *mcp.Server, client *apiclient.Client) {
	// ref: e54522768e0c
	addTool(server, &mcp.Tool{
		Name:        "reverse_dns_check",
		Description: "Reverse DNS of each server address compared with a mail host name. Read only.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in reverseDNSInput) (*mcp.CallToolResult, apiclient.ReverseDNS, error) {
		r, err := client.GetReverseDNS(ctx, in.Name)
		if err != nil {
			return nil, apiclient.ReverseDNS{}, fmt.Errorf("reverse dns check: %w", err)
		}
		return nil, r, nil
	})
}
