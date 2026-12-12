package mcptools

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/glincker/levelrail/internal/apiclient"
)

type appTimelineInput struct {
	Name  string `json:"name" jsonschema:"the app's name"`
	Limit int    `json:"limit,omitempty" jsonschema:"how many entries to return, newest first (default 20, max 200)"`
}

type setAppDomainsInput struct {
	Name    string   `json:"name" jsonschema:"the app's name"`
	Domains []string `json:"domains" jsonschema:"complete domain list; replaces the current one"`
}

const defaultTimelineLimit = 20

// registerAppTimelineTools adds the app timeline and pending-changes reads
// and the domain-list setter.
func registerAppTimelineTools(server *mcp.Server, client *apiclient.Client) {
	addTool(server, &mcp.Tool{
		Name:        "get_app_timeline",
		Description: "App history, newest first: deploys, rollbacks, restarts, env and config changes (keys only), scaling, with actor and status. Untrusted titles.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in appTimelineInput) (*mcp.CallToolResult, apiclient.TimelineResponse, error) {
		limit := in.Limit
		if limit <= 0 {
			limit = defaultTimelineLimit
		}
		resp, err := client.GetAppTimeline(ctx, in.Name, limit, "")
		if err != nil {
			return nil, apiclient.TimelineResponse{}, fmt.Errorf("get timeline for app %q: %w", in.Name, err)
		}
		return nil, resp, nil
	})

	addTool(server, &mcp.Tool{
		Name:        "get_app_egress_log",
		Description: "Outbound lookups an app made and destinations its egress allowlist dropped (verdict deny, count, last seen). Read only.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in appNameInput) (*mcp.CallToolResult, apiclient.EgressLog, error) {
		res, err := client.AppEgressLog(ctx, in.Name, 0)
		if err != nil {
			return nil, apiclient.EgressLog{}, fmt.Errorf("get egress log for app %q: %w", in.Name, err)
		}
		return nil, res, nil
	})

	addTool(server, &mcp.Tool{
		Name:        "get_app_pending_changes",
		Description: "Saved env, secret and config changes the running container lacks yet (key names only) and whether a restart would apply them.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in appNameInput) (*mcp.CallToolResult, apiclient.PendingChanges, error) {
		res, err := client.GetPendingChanges(ctx, in.Name)
		if err != nil {
			return nil, apiclient.PendingChanges{}, fmt.Errorf("get pending changes for app %q: %w", in.Name, err)
		}
		return nil, res, nil
	})

	addTool(server, &mcp.Tool{
		Name:        "set_app_domains",
		Description: "Replace an app's domain list, changing nothing else. A domain owned by another app is refused with a conflict and nothing changes.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in setAppDomainsInput) (*mcp.CallToolResult, apiclient.EditDomainsResult, error) {
		domains := make([]string, 0, len(in.Domains))
		for _, d := range in.Domains {
			if d = strings.ToLower(strings.TrimSpace(d)); d != "" && !slices.Contains(domains, d) {
				domains = append(domains, d)
			}
		}
		updated, err := client.EditAppDomains(ctx, in.Name, apiclient.EditDomainsRequest{Set: &domains})
		if err != nil {
			return nil, apiclient.EditDomainsResult{}, fmt.Errorf("set domains for app %q: %w", in.Name, err)
		}
		return nil, updated, nil
	})
}
