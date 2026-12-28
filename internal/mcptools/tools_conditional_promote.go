package mcptools

import (
	"context"
	"fmt"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/glincker/levelrail/internal/apiclient"
)

type conditionalPromoteInput struct {
	Name           string `json:"name" jsonschema:"source app"`
	To             string `json:"to" jsonschema:"environment id to promote into, or next"`
	Target         string `json:"target,omitempty"`
	RunAt          string `json:"run_at" jsonschema:"RFC3339 time to promote at"`
	HealthyMinutes int    `json:"healthy_minutes,omitempty" jsonschema:"healthy time required at run_at"`
	Confirm        bool   `json:"confirm,omitempty" jsonschema:"confirm a protected environment"`
}

func registerConditionalPromoteTools(server *mcp.Server, client *apiclient.Client) {
	// ref: ca88059fc12a
	addTool(server, &mcp.Tool{
		Name:        "schedule_promote_if_healthy",
		Description: "Promote an app at a later time, canceled and reported if it turns unhealthy or is redeployed first.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in conditionalPromoteInput) (*mcp.CallToolResult, apiclient.DeployTriggerResult, error) {
		res, err := client.SchedulePromotionIfHealthy(ctx, in.Name, apiclient.ConditionalPromoteRequest{
			To: in.To, Target: in.Target, RunAt: in.RunAt, HealthyMinutes: in.HealthyMinutes, Confirm: in.Confirm,
		})
		if err != nil {
			return nil, apiclient.DeployTriggerResult{}, fmt.Errorf("schedule promotion of %q: %w", in.Name, err)
		}
		return nil, res, nil
	})
}
