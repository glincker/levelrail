package mcptools

import (
	"context"
	"fmt"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const (
	previewDeploying  = "deploying"
	previewActive     = "active"
	previewNotRunning = "not_running"
)

type waitForPreviewInput struct {
	Name           string `json:"name" jsonschema:"app name"`
	PR             int    `json:"pr_number" jsonschema:"pull request number"`
	MaxWaitSeconds int    `json:"max_wait_seconds,omitempty" jsonschema:"block at most this long, capped by the server limit (default 55)"`
}

type waitForPreviewOutput struct {
	App       string `json:"app"`
	PR        int    `json:"pr_number"`
	Status    string `json:"status" jsonschema:"deploying, active, failed, awaiting_approval, limit_reached, removing or still_running (server unreachable)"`
	State     string `json:"state,omitempty" jsonschema:"container state of a live preview"`
	PollAgain bool   `json:"poll_again" jsonschema:"true when the preview is still deploying: call again"`
	URL       string `json:"url,omitempty" jsonschema:"set once the preview is active"`
	HeadSHA   string `json:"head_sha,omitempty"`
	Failure   string `json:"failure,omitempty" jsonschema:"why the preview is not serving"`
}

func previewOutcome(p apiclient.PreviewEnvironmentResource) waitForPreviewOutput {
	// ref: 603ef6fb787a
	out := waitForPreviewOutput{
		App: p.AppName, PR: p.PRNumber, Status: p.Status, State: p.State, HeadSHA: p.HeadSHA,
		PollAgain: p.Status == previewDeploying,
	}
	if p.Status == previewActive && p.State != previewNotRunning && p.Domain != "" {
		out.URL = "https://" + p.Domain
	}
	if p.Status != previewDeploying && (p.Status != previewActive || p.State == previewNotRunning) {
		out.Failure = maskText(p.StatusReason)
	}
	return out
}

// waitPreview polls the preview list until the preview leaves deploying or the window closes.
func waitPreview(ctx context.Context, client *apiclient.Client, in waitForPreviewInput) (waitForPreviewOutput, error) {
	limit := envSeconds(EnvWaitWindow, defaultWaitWindow)
	if in.MaxWaitSeconds > 0 && time.Duration(in.MaxWaitSeconds)*time.Second < limit {
		limit = time.Duration(in.MaxWaitSeconds) * time.Second
	}
	interval := envSeconds(EnvWaitInterval, defaultWaitInterval)
	deadline := time.Now().Add(limit)
	last := waitForPreviewOutput{App: in.Name, PR: in.PR, Status: deployStillRunning, PollAgain: true}
	for {
		previews, err := client.ListPreviewEnvironments(ctx, in.Name)
		switch {
		case err == nil:
			found := false
			for _, p := range previews {
				if p.PRNumber == in.PR {
					last, found = previewOutcome(p), true
					break
				}
			}
			if !found {
				return waitForPreviewOutput{}, fmt.Errorf("no preview for pull request %d", in.PR)
			}
			if !last.PollAgain {
				return last, nil
			}
		case ctx.Err() != nil || !transientWaitError(err):
			return waitForPreviewOutput{}, err
		}
		if time.Until(deadline) <= interval {
			return last, nil
		}
		select {
		case <-ctx.Done():
			return waitForPreviewOutput{}, ctx.Err()
		case <-time.After(interval):
		}
	}
}

func registerPreviewWaitTool(server *mcp.Server, client *apiclient.Client) {
	addTool(server, &mcp.Tool{
		Name:        "wait_for_preview",
		Description: "Wait for a preview to finish deploying: URL, state and failure cause. Blocks ~55s; poll_again means call again. Changes nothing.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in waitForPreviewInput) (*mcp.CallToolResult, waitForPreviewOutput, error) {
		if in.PR <= 0 {
			return nil, waitForPreviewOutput{}, fmt.Errorf("wait_for_preview: pr_number must be a positive pull request number")
		}
		out, err := waitPreview(ctx, client, in)
		if err != nil {
			return nil, waitForPreviewOutput{}, fmt.Errorf("wait for preview %d of app %q: %w", in.PR, in.Name, err)
		}
		return nil, out, nil
	})
}
