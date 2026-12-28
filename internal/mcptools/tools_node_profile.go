package mcptools

import (
	"context"
	"fmt"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type nodeProfileInput struct {
	SourceID    string   `json:"source_id" jsonschema:"server to copy from"`
	Targets     []string `json:"targets" jsonschema:"server ids to copy onto"`
	Sections    []string `json:"sections,omitempty" jsonschema:"labels, thresholds, guardrails, patch_safety, empty for all"`
	Fingerprint string   `json:"fingerprint,omitempty" jsonschema:"fingerprint from the preview, needed to apply"`
}

func registerNodeProfileTools(server *mcp.Server, client *apiclient.Client) {
	// ref: b24b9ceafebb
	run := func(ctx context.Context, in nodeProfileInput, fingerprint string) (apiclient.NodeProfileResult, error) {
		r, err := client.CopyNodeProfile(ctx, in.SourceID, in.Targets, in.Sections, fingerprint)
		if err != nil {
			return apiclient.NodeProfileResult{}, fmt.Errorf("copy server settings: %w", err)
		}
		return r, nil
	}
	addTool(server, &mcp.Tool{
		Name:        "preview_server_settings_copy",
		Description: "What copying one server's settings onto others would change. Changes nothing.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in nodeProfileInput) (*mcp.CallToolResult, apiclient.NodeProfileResult, error) {
		r, err := run(ctx, in, "")
		return nil, r, err
	})
	addTool(server, &mcp.Tool{
		Name:        "apply_server_settings_copy",
		Description: "Copies settings onto servers after the user confirmed the preview.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in nodeProfileInput) (*mcp.CallToolResult, apiclient.NodeProfileResult, error) {
		if in.Fingerprint == "" {
			return nil, apiclient.NodeProfileResult{}, fmt.Errorf("copy server settings: preview first and pass its fingerprint")
		}
		r, err := run(ctx, in, in.Fingerprint)
		return nil, r, err
	})
}
