package mcptools

import (
	"context"
	"errors"
	"fmt"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/glincker/levelrail/internal/apiclient"
)

type previewActionInput struct {
	Name    string `json:"name" jsonschema:"app name"`
	PR      int    `json:"pr_number" jsonschema:"pull request number"`
	Confirm string `json:"confirm" jsonschema:"must equal name"`
}

type approvePreviewInput struct {
	Name    string `json:"name" jsonschema:"app name"`
	PR      int    `json:"pr_number" jsonschema:"pull request number"`
	HeadSHA string `json:"head_sha" jsonschema:"the reviewed commit; empty with dry_run"`
	Confirm string `json:"confirm" jsonschema:"must equal name; empty with dry_run"`
	DryRun  bool   `json:"dry_run,omitempty" jsonschema:"show the held preview, change nothing"`
}

type previewActionOutput struct {
	App     string `json:"app"`
	PR      int    `json:"pr_number"`
	Status  string `json:"status"`
	DryRun  bool   `json:"dry_run,omitempty"`
	HeadSHA string `json:"head_sha,omitempty"`
	Branch  string `json:"branch,omitempty"`
	Repo    string `json:"head_repo,omitempty"`
	Fork    bool   `json:"is_fork,omitempty"`
	Warning string `json:"warning,omitempty"`
}

const approveWarning = "Approving runs this pull request's code, possibly from a fork, on your server. Review the commit first."

func checkPreviewAction(tool string, in previewActionInput) error {
	// ref: d55d6df9489c
	if err := requireConfirm(tool, "name", in.Name, in.Confirm); err != nil {
		return err
	}
	if in.PR <= 0 {
		return fmt.Errorf("%s: pr_number must be a positive pull request number", tool)
	}
	return nil
}

func addPreviewAction(server *mcp.Server, name, desc string, do func(context.Context, string, int) (apiclient.PreviewEnvironmentResource, error)) {
	addTool(server, &mcp.Tool{Name: name, Description: desc + " Needs confirm equal to the app name."},
		func(ctx context.Context, _ *mcp.CallToolRequest, in previewActionInput) (*mcp.CallToolResult, apiclient.PreviewEnvironmentResource, error) {
			if err := checkPreviewAction(name, in); err != nil {
				return nil, apiclient.PreviewEnvironmentResource{}, err
			}
			p, err := do(ctx, in.Name, in.PR)
			if err != nil {
				return nil, apiclient.PreviewEnvironmentResource{}, fmt.Errorf("%s: preview %d of app %q: %w", name, in.PR, in.Name, err)
			}
			return nil, p, nil
		})
}

func registerPreviewActionTools(server *mcp.Server, client *apiclient.Client) {
	addPreviewAction(server, "redeploy_preview", "Rebuild a preview at its recorded commit; a fork preview awaiting approval is refused.",
		func(ctx context.Context, app string, pr int) (apiclient.PreviewEnvironmentResource, error) {
			return client.RedeployPreviewEnvironment(ctx, app, pr, "")
		})
	addPreviewAction(server, "wake_preview", "Start a stopped or sleeping preview.", client.WakePreviewEnvironment)
	addPreviewAction(server, "stop_preview", "Stop a preview's containers and keep it; wake_preview starts it again.", client.StopPreviewEnvironment)

	addTool(server, &mcp.Tool{
		Name:        "teardown_preview",
		Description: "Remove one preview and its preview databases. Needs confirm equal to the app name.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in previewActionInput) (*mcp.CallToolResult, previewActionOutput, error) {
		if err := checkPreviewAction("teardown_preview", in); err != nil {
			return nil, previewActionOutput{}, err
		}
		if err := client.TeardownPreviewEnvironment(ctx, in.Name, in.PR); err != nil {
			return nil, previewActionOutput{}, fmt.Errorf("teardown preview %d of app %q: %w", in.PR, in.Name, err)
		}
		return nil, previewActionOutput{App: in.Name, PR: in.PR, Status: "removed"}, nil
	})

	addTool(server, &mcp.Tool{
		Name:        "run_held_preview",
		Description: "Approve a held fork preview: this RUNS THE PULL REQUEST'S CODE on your server. Never shares secrets. dry_run first, have the user review head_sha, then confirm equal to name.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in approvePreviewInput) (*mcp.CallToolResult, previewActionOutput, error) {
		out := previewActionOutput{App: in.Name, PR: in.PR, DryRun: in.DryRun, Warning: approveWarning}
		if in.DryRun {
			previews, err := client.ListPreviewEnvironments(ctx, in.Name)
			if err != nil {
				return nil, previewActionOutput{}, fmt.Errorf("list previews of app %q: %w", in.Name, err)
			}
			for _, p := range previews {
				if p.PRNumber == in.PR {
					out.Status, out.HeadSHA, out.Branch, out.Repo, out.Fork = p.Status, p.HeadSHA, p.Branch, p.HeadRepo, p.IsFork
					return nil, out, nil
				}
			}
			return nil, previewActionOutput{}, fmt.Errorf("run_held_preview: app %q has no preview for pull request %d", in.Name, in.PR)
		}
		if err := checkPreviewAction("run_held_preview", previewActionInput{Name: in.Name, PR: in.PR, Confirm: in.Confirm}); err != nil {
			return nil, previewActionOutput{}, err
		}
		if in.HeadSHA == "" {
			return nil, previewActionOutput{}, errors.New("run_held_preview: head_sha is required: name the commit the user reviewed")
		}
		res, err := client.ApprovePreviewEnvironment(ctx, in.Name, in.PR, in.HeadSHA)
		if err != nil {
			return nil, previewActionOutput{}, fmt.Errorf("approve preview %d of app %q: %w", in.PR, in.Name, err)
		}
		out.Status, out.HeadSHA = res.Status, in.HeadSHA
		return nil, out, nil
	})
}
