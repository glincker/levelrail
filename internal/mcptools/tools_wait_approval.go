package mcptools

import (
	"context"
	"fmt"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type waitForApprovalInput struct {
	ID             string `json:"id" jsonschema:"the deploy approval's ID"`
	MaxWaitSeconds int    `json:"max_wait_seconds,omitempty" jsonschema:"block at most this long, capped by the server limit (default 55)"`
}

type waitForApprovalOutput struct {
	Status    string                           `json:"status" jsonschema:"pending, approving, approved, rejected or expired"`
	PollAgain bool                             `json:"poll_again" jsonschema:"true while undecided: call again with the same id"`
	Approval  apiclient.DeployApprovalResource `json:"approval"`
}

func registerWaitApprovalTool(server *mcp.Server, client *apiclient.Client) {
	// ref: dede1ca81377
	addTool(server, &mcp.Tool{
		Name:        "wait_for_deploy_approval",
		Description: "Wait for a held deploy or action to be approved, rejected or expired. Blocks ~55s; poll_again means call again.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in waitForApprovalInput) (*mcp.CallToolResult, waitForApprovalOutput, error) {
		limit := envSeconds(EnvWaitWindow, defaultWaitWindow)
		if m := time.Duration(in.MaxWaitSeconds) * time.Second; m > 0 && m < limit {
			limit = m
		}
		a, settled, err := client.WaitForDeployApproval(ctx, in.ID, apiclient.WaitOptions{Interval: envSeconds(EnvWaitInterval, defaultWaitInterval), Window: limit})
		if err != nil {
			return nil, waitForApprovalOutput{}, fmt.Errorf("wait for deploy approval %q: %w", in.ID, err)
		}
		return nil, waitForApprovalOutput{Status: a.Status, PollAgain: !settled, Approval: a}, nil
	})
}
