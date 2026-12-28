package mcptools

import (
	"context"
	"fmt"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func registerDomainFirewallTools(server *mcp.Server, client *apiclient.Client) {
	// ref: e86f286aa407
	addTool(server, &mcp.Tool{
		Name:        "domain_firewall_plan",
		Description: "Preview which inbound 80 and 443 rules the cloud firewall of this server lacks. Read only.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in domainHTTPSCheckInput) (*mcp.CallToolResult, apiclient.DomainFirewallFix, error) {
		r, err := client.DomainFirewallPlan(ctx, in.Domain)
		if err != nil {
			return nil, apiclient.DomainFirewallFix{}, fmt.Errorf("firewall plan for %q: %w", in.Domain, err)
		}
		return nil, r, nil
	})
}
