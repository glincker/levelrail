package mcptools

import (
	"context"
	"fmt"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func registerAlertTools(server *mcp.Server, client *apiclient.Client) {
	addTool(server, &mcp.Tool{
		Name:        "list_alert_rules",
		Description: "List an app's alert rules of every kind, disabled included, with firing state.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in appNameInput) (*mcp.CallToolResult, []apiclient.AlertRuleResource, error) {
		rules, err := client.ListAlertRules(ctx, in.Name)
		if err != nil {
			return nil, nil, fmt.Errorf("list alert rules for app %q: %w", in.Name, err)
		}
		for i := range rules {
			rules[i].NotifyURL = ""
		}
		return nil, rules, nil
	})

	addTool(server, &mcp.Tool{
		Name:        "copy_alert_rules",
		Description: "Add an app's alert rules to other apps; existing ones are skipped. dry_run previews.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in copyAlertRulesInput) (*mcp.CallToolResult, apiclient.CopyAlertRulesResult, error) {
		out, err := client.CopyAlertRules(ctx, in.Name, in.Targets, in.DryRun)
		if err != nil {
			return nil, apiclient.CopyAlertRulesResult{}, fmt.Errorf("copy alert rules of app %q: %w", in.Name, err)
		}
		return nil, out, nil
	})

	addTool(server, &mcp.Tool{
		Name:        "get_slo_status",
		Description: "An app's error budget and burn rate per alert tier (availability, or latency with latency_ms).",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in sloStatusInput) (*mcp.CallToolResult, *apiclient.SLOPreviewResource, error) {
		cfg := apiclient.AlertSLOConfig{Objective: "availability", Target: in.Target, LatencyMs: in.LatencyMs}
		if in.LatencyMs > 0 {
			cfg.Objective = "latency"
		}
		out, err := client.GetSLOPreview(ctx, in.Name, cfg)
		if err != nil {
			return nil, nil, fmt.Errorf("get slo status for app %q: %w", in.Name, err)
		}
		return nil, out, nil
	})

	addTool(server, &mcp.Tool{
		Name:        "create_alert_rule",
		Description: "Add an alert rule to an app.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in createAlertRuleInput) (*mcp.CallToolResult, apiclient.AlertRuleResource, error) {
		rule, err := client.CreateAlertRule(ctx, in.App, apiclient.CreateAlertRuleRequest{
			Name: in.Name, Kind: in.Kind, Metric: in.Metric, Comparator: in.Comparator, Threshold: in.Threshold,
			ForDuration: in.ForDuration, RestartCountThreshold: in.RestartCountThreshold, RestartWindow: in.RestartWindow,
			ScheduledTaskID: in.ScheduledTaskID, ChannelID: in.ChannelID, Enabled: true,
		})
		if err != nil {
			return nil, apiclient.AlertRuleResource{}, fmt.Errorf("create alert rule for app %q: %w", in.App, err)
		}
		rule.NotifyURL = ""
		return nil, rule, nil
	})
}

// createAlertRuleInput takes no notify URL: such URLs often carry a token.
type createAlertRuleInput struct {
	App                   string  `json:"app"`
	Name                  string  `json:"name"`
	Kind                  string  `json:"kind" jsonschema:"threshold, crashloop or scheduled_task_failure"`
	Metric                string  `json:"metric,omitempty" jsonschema:"threshold only, e.g. cpu_percent"`
	Comparator            string  `json:"comparator,omitempty" jsonschema:">, <, >= or <="`
	Threshold             float64 `json:"threshold,omitempty"`
	ForDuration           string  `json:"for_duration,omitempty" jsonschema:"e.g. 5m"`
	RestartCountThreshold int     `json:"restart_count_threshold,omitempty"`
	RestartWindow         string  `json:"restart_window,omitempty"`
	ScheduledTaskID       string  `json:"scheduled_task_id,omitempty"`
	ChannelID             string  `json:"channel_id,omitempty" jsonschema:"notification channel id"`
}

type copyAlertRulesInput struct {
	Name    string   `json:"name" jsonschema:"app to copy from"`
	Targets []string `json:"targets" jsonschema:"apps to copy to"`
	DryRun  bool     `json:"dry_run,omitempty"`
}

type sloStatusInput struct {
	Name      string  `json:"name" jsonschema:"the app's name"`
	Target    float64 `json:"target,omitempty" jsonschema:"SLO target as a percentage of good requests (default 99.9)"`
	LatencyMs float64 `json:"latency_ms,omitempty" jsonschema:"latency SLO: a request is good within this many milliseconds"`
}
