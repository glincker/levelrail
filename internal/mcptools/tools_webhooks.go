package mcptools

import (
	"context"
	"fmt"
	"net/url"
	"regexp"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// registerWebhookTools registers inbound delivery reads and outbound event
// webhook list and test. Replaying a stored delivery can trigger a real build and
// deploy, and unlike deploy_app/rollback_app there is no close
// precedent for a write tool here, so replay is left to the CLI/dashboard.
func registerWebhookTools(server *mcp.Server, client *apiclient.Client) {
	addTool(server, &mcp.Tool{
		Name:        "list_webhook_deliveries",
		Description: "List an app's recent inbound git webhook requests, newest first, verified or not. Debugs why a push did not trigger a deploy.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in webhookDeliveriesInput) (*mcp.CallToolResult, []apiclient.WebhookDeliveryResource, error) {
		deliveries, err := client.ListWebhookDeliveries(ctx, in.Name, apiclient.ListWebhookDeliveriesOptions{
			Limit:  in.Limit,
			Before: in.Before,
		})
		if err != nil {
			return nil, nil, fmt.Errorf("list webhook deliveries for app %q: %w", in.Name, err)
		}
		return nil, deliveries, nil
	})

	addTool(server, &mcp.Tool{
		Name:        "list_event_webhooks",
		Description: "Outbound event webhooks: events and delivery counts. URL is host only.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, _ struct{}) (*mcp.CallToolResult, []eventWebhookSummary, error) {
		hooks, err := client.ListEventWebhooks(ctx)
		if err != nil {
			return nil, nil, fmt.Errorf("list event webhooks: %w", err)
		}
		out := make([]eventWebhookSummary, 0, len(hooks))
		for _, h := range hooks {
			out = append(out, eventWebhookSummary{
				ID: h.ID, Name: h.Name, Host: hostOnly(h.URL), Enabled: h.Enabled, Events: h.Events,
				Pending: h.Pending, Delivered: h.Delivered, Dead: h.Dead, LastStatus: h.LastStatus,
			})
		}
		return nil, out, nil
	})

	addTool(server, &mcp.Tool{
		Name:        "test_event_webhook",
		Description: "Send a test event to one outbound webhook.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in eventWebhookIDInput) (*mcp.CallToolResult, apiclient.EventWebhookTestResult, error) {
		out, err := client.TestEventWebhook(ctx, in.ID)
		if err != nil {
			return nil, apiclient.EventWebhookTestResult{}, fmt.Errorf("test event webhook %q: %w", in.ID, err)
		}
		// A transport error quotes the full URL, which can carry a token.
		out.Error = urlPattern.ReplaceAllStringFunc(out.Error, hostOnly)
		return nil, out, nil
	})
}

var urlPattern = regexp.MustCompile(`https?://[^\s"']+`)

// hostOnly drops userinfo, path and query, where webhook URLs keep their secrets.
func hostOnly(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return "[redacted]"
	}
	return u.Scheme + "://" + u.Host
}

// eventWebhookSummary has no signing secret field, so none can leak.
type eventWebhookSummary struct {
	ID         string   `json:"id"`
	Name       string   `json:"name"`
	Host       string   `json:"host"`
	Enabled    bool     `json:"enabled"`
	Events     []string `json:"events"`
	Pending    int      `json:"pending"`
	Delivered  int      `json:"delivered"`
	Dead       int      `json:"dead"`
	LastStatus int      `json:"last_status"`
}

type eventWebhookIDInput struct {
	ID string `json:"id"`
}

type webhookDeliveriesInput struct {
	Name   string `json:"name" jsonschema:"the app's name"`
	Limit  int    `json:"limit,omitempty" jsonschema:"max deliveries to return, default the server's own default"`
	Before string `json:"before,omitempty" jsonschema:"only deliveries before this RFC3339 timestamp, for paging backward"`
}
