package mcptools

import (
	"context"
	"fmt"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type listSilencesInput struct {
	IncludeExpired bool `json:"include_expired,omitempty" jsonschema:"also list expired silences (kept as history)"`
}

type createSilenceInput struct {
	RuleIDs    []string          `json:"rule_ids,omitempty" jsonschema:"only alerts from these rule IDs"`
	Apps       []string          `json:"apps,omitempty" jsonschema:"only alerts of these apps"`
	Nodes      []string          `json:"nodes,omitempty" jsonschema:"only alerts of apps placed on these nodes (name or ID)"`
	Kinds      []string          `json:"kinds,omitempty" jsonschema:"only these rule kinds, e.g. threshold, crashloop"`
	Severities []string          `json:"severities,omitempty" jsonschema:"only info, warning or critical alerts"`
	Labels     map[string]string `json:"labels,omitempty" jsonschema:"only rules carrying all of these labels"`
	Duration   string            `json:"duration" jsonschema:"how long to silence, e.g. 1h, 4h, 24h (at most 90 days)"`
	Reason     string            `json:"reason,omitempty" jsonschema:"why the alerts are silenced"`
}

type silenceAlertRuleInput struct {
	App      string `json:"app" jsonschema:"the app that owns the rule"`
	RuleID   string `json:"rule_id" jsonschema:"the alert rule to silence"`
	Duration string `json:"duration" jsonschema:"how long to silence, e.g. 1h, 4h, 24h"`
	Reason   string `json:"reason,omitempty" jsonschema:"why the rule is silenced"`
}

type expireSilenceInput struct {
	ID string `json:"id" jsonschema:"the silence ID to end now"`
}

type alertHistoryInput struct {
	App     string `json:"app,omitempty" jsonschema:"only this app"`
	RuleID  string `json:"rule_id,omitempty" jsonschema:"only this rule"`
	Outcome string `json:"outcome,omitempty" jsonschema:"sent, silenced, grouped, inhibited, failed, ratelimited, flapping, skipped"`
	Event   string `json:"event,omitempty" jsonschema:"fired, resolved, flapping or flap_ended"`
	Since   string `json:"since,omitempty" jsonschema:"RFC 3339 lower bound"`
	Limit   int    `json:"limit,omitempty" jsonschema:"maximum entries, newest first (default 50)"`

	IncludeChanges bool `json:"include_changes,omitempty" jsonschema:"attach likely causing app changes"`
}

func registerAlertNoiseTools(server *mcp.Server, client *apiclient.Client) {
	addTool(server, &mcp.Tool{
		Name:        "list_alert_silences",
		Description: "List alert silences (active and pending; include_expired adds expired).",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in listSilencesInput) (*mcp.CallToolResult, []apiclient.SilenceResource, error) {
		out, err := client.ListAlertSilences(ctx, in.IncludeExpired)
		if err != nil {
			return nil, nil, fmt.Errorf("list alert silences: %w", err)
		}
		return nil, out, nil
	})

	addTool(server, &mcp.Tool{
		Name:        "create_alert_silence",
		Description: "Silence alerts matching all given filters (one or more) for a duration. Undo: expire_alert_silence.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in createSilenceInput) (*mcp.CallToolResult, apiclient.SilenceResource, error) {
		m := apiclient.SilenceMatchers{RuleIDs: in.RuleIDs, Apps: in.Apps, Nodes: in.Nodes, Kinds: in.Kinds, Severities: in.Severities, Labels: in.Labels}
		out, err := client.CreateAlertSilence(ctx, apiclient.CreateSilenceRequest{Matchers: m, Duration: in.Duration, Reason: in.Reason})
		if err != nil {
			return nil, apiclient.SilenceResource{}, fmt.Errorf("create alert silence: %w", err)
		}
		return nil, out, nil
	})

	addTool(server, &mcp.Tool{
		Name:        "silence_alert_rule",
		Description: "Silence one alert rule of an app. Undo: expire_alert_silence.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in silenceAlertRuleInput) (*mcp.CallToolResult, apiclient.SilenceResource, error) {
		out, err := client.SilenceAlertRule(ctx, in.App, in.RuleID, in.Duration, in.Reason)
		if err != nil {
			return nil, apiclient.SilenceResource{}, fmt.Errorf("silence alert rule %q of app %q: %w", in.RuleID, in.App, err)
		}
		return nil, out, nil
	})

	addTool(server, &mcp.Tool{
		Name:        "expire_alert_silence",
		Description: "End a silence now; it stays in history.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in expireSilenceInput) (*mcp.CallToolResult, apiclient.SilenceResource, error) {
		out, err := client.ExpireAlertSilence(ctx, in.ID)
		if err != nil {
			return nil, apiclient.SilenceResource{}, fmt.Errorf("expire alert silence %q: %w", in.ID, err)
		}
		return nil, out, nil
	})

	addTool(server, &mcp.Tool{
		Name:        "list_maintenance_windows",
		Description: "List recurring maintenance windows, active state and next start.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, _ struct{}) (*mcp.CallToolResult, []apiclient.MaintenanceWindowResource, error) {
		out, err := client.ListMaintenanceWindows(ctx)
		if err != nil {
			return nil, nil, fmt.Errorf("list maintenance windows: %w", err)
		}
		return nil, out, nil
	})

	addTool(server, &mcp.Tool{
		Name:        "list_alert_history",
		Description: "Alert firings and resolutions, newest first, with notification outcomes.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in alertHistoryInput) (*mcp.CallToolResult, []apiclient.AlertHistoryEntry, error) {
		q := apiclient.AlertHistoryQuery{App: in.App, RuleID: in.RuleID, Outcome: in.Outcome, Event: in.Event, Since: in.Since, Limit: in.Limit, IncludeChanges: in.IncludeChanges}
		out, err := client.ListAlertHistory(ctx, q)
		if err != nil {
			return nil, nil, fmt.Errorf("list alert history: %w", err)
		}
		return nil, out, nil
	})

	addTool(server, &mcp.Tool{
		Name:        "get_status_page",
		Description: "Status page settings, content preview and custom domain state.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, _ struct{}) (*mcp.CallToolResult, statusPageOutput, error) {
		settings, err := client.GetStatusPage(ctx)
		if err != nil {
			return nil, statusPageOutput{}, fmt.Errorf("get status page: %w", err)
		}
		preview, err := client.StatusPagePreview(ctx)
		if err != nil {
			return nil, statusPageOutput{}, fmt.Errorf("preview status page: %w", err)
		}
		out := statusPageOutput{Settings: settings, Preview: preview}
		if settings.CustomDomain != "" {
			domain, err := client.StatusPageDomain(ctx, false)
			if err != nil {
				return nil, statusPageOutput{}, fmt.Errorf("check status page domain: %w", err)
			}
			out.Domain = &domain
		}
		return nil, out, nil
	})

	addTool(server, &mcp.Tool{
		Name:        "list_status_pages",
		Description: "Extra status pages: path, publish and password state, component ids.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, _ struct{}) (*mcp.CallToolResult, []apiclient.StatusSubPage, error) {
		out, err := client.ListStatusSubPages(ctx)
		if err != nil {
			return nil, nil, fmt.Errorf("list status pages: %w", err)
		}
		return nil, out, nil
	})

	addTool(server, &mcp.Tool{
		Name:        "list_status_incidents",
		Description: "List operator-authored status page incidents and maintenance announcements with their updates.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, _ struct{}) (*mcp.CallToolResult, []apiclient.StatusIncident, error) {
		out, err := client.ListStatusIncidents(ctx)
		if err != nil {
			return nil, nil, fmt.Errorf("list status incidents: %w", err)
		}
		return nil, out, nil
	})
}

type statusPageOutput struct {
	Settings apiclient.StatusPageSettings `json:"settings"`
	Preview  apiclient.StatusPageView     `json:"preview"`
	Domain   *apiclient.StatusPageDomain  `json:"domain,omitempty"`
}
