package mcptools

import (
	"context"
	"fmt"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// The CLI's monitors create defaults, the server still checks both.
const (
	monitorDefaultInterval = 60 * time.Second
	monitorDefaultTimeout  = 5 * time.Second
)

// createMonitorInput takes no request headers: they often carry credentials.
type createMonitorInput struct {
	Name            string `json:"name"`
	URL             string `json:"url" jsonschema:"http or https URL to check"`
	Method          string `json:"method,omitempty" jsonschema:"default GET"`
	IntervalSeconds int    `json:"interval_seconds,omitempty" jsonschema:"default 60"`
	TimeoutMS       int    `json:"timeout_ms,omitempty" jsonschema:"default 5000"`
	Contains        string `json:"contains,omitempty" jsonschema:"text the reply must contain"`
	FollowRedirects bool   `json:"follow_redirects,omitempty"`
}

func registerMonitorCreateTools(server *mcp.Server, client *apiclient.Client) {
	// ref: 0088cf39324b
	addTool(server, &mcp.Tool{
		Name:        "create_monitor",
		Description: "Create an HTTP uptime monitor for a URL.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in createMonitorInput) (*mcp.CallToolResult, monitorSummary, error) {
		if in.IntervalSeconds == 0 {
			in.IntervalSeconds = int(monitorDefaultInterval / time.Second)
		}
		if in.TimeoutMS == 0 {
			in.TimeoutMS = int(monitorDefaultTimeout / time.Millisecond)
		}
		m, err := client.CreateMonitor(ctx, apiclient.Monitor{
			Name: in.Name, Kind: "http", URL: in.URL, Method: in.Method, IntervalSeconds: in.IntervalSeconds,
			TimeoutMS: in.TimeoutMS, Contains: in.Contains, FollowRedirects: in.FollowRedirects,
		})
		if err != nil {
			return nil, monitorSummary{}, fmt.Errorf("create monitor %q: %w", in.Name, err)
		}
		return nil, monitorSummary{ID: m.ID, Name: m.Name, Kind: m.Kind, Target: monitorTarget(m), Interval: m.IntervalSeconds, Enabled: m.Enabled == nil || *m.Enabled}, nil
	})
}
