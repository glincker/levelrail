package mcptools

import (
	"context"
	"fmt"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/glincker/levelrail/internal/apiclient"
)

type gitRepoInput struct {
	Owner string `json:"owner" jsonschema:"owner"`
	Repo  string `json:"repo" jsonschema:"repo"`
}

type gitFileGetInput struct {
	gitRepoInput
	Path string `json:"path" jsonschema:"file path"`
	Ref  string `json:"ref,omitempty" jsonschema:"branch, tag or commit"`
}

type gitFilePutInput struct {
	gitRepoInput
	Path    string `json:"path" jsonschema:"file path"`
	Content string `json:"content" jsonschema:"full new text"`
	Message string `json:"message" jsonschema:"commit message"`
	Branch  string `json:"branch,omitempty" jsonschema:"branch to write, created if missing, never the default"`
	Base    string `json:"base,omitempty" jsonschema:"fork point, default branch if empty"`
	OpenPR  bool   `json:"open_pr,omitempty" jsonschema:"open a pull request"`
}

type gitPROpenInput struct {
	gitRepoInput
	Head  string `json:"head" jsonschema:"branch with the changes"`
	Base  string `json:"base,omitempty" jsonschema:"target, default branch if empty"`
	Title string `json:"title" jsonschema:"title"`
	Body  string `json:"body,omitempty" jsonschema:"description"`
}

type gitExportInput struct {
	App       string `json:"app" jsonschema:"app name"`
	Repo      string `json:"repo" jsonschema:"owner/name"`
	Path      string `json:"path,omitempty" jsonschema:"file, default levelrail.yaml"`
	DriftOnly bool   `json:"drift_only,omitempty" jsonschema:"compare only"`
	OpenPR    bool   `json:"open_pr,omitempty" jsonschema:"open a pull request"`
}

func registerGitWritebackTools(server *mcp.Server, client *apiclient.Client) {
	// ref: 423423c4d0e7
	addTool(server, &mcp.Tool{
		Name:        "git_file_get",
		Description: "Read a file from a connected repository.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in gitFileGetInput) (*mcp.CallToolResult, apiclient.GitFile, error) {
		f, err := client.GetGitFile(ctx, apiclient.GitForge{}, in.Owner, in.Repo, in.Ref, in.Path)
		if err != nil {
			return nil, apiclient.GitFile{}, fmt.Errorf("read %s from %s/%s: %w", in.Path, in.Owner, in.Repo, err)
		}
		return nil, f, nil
	})

	addTool(server, &mcp.Tool{
		Name:        "git_file_put",
		Description: "Commit one file to a branch as the bot, optionally with a pull request. Refuses secrets and the default branch; may be held for approval.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in gitFilePutInput) (*mcp.CallToolResult, apiclient.GitCommitResult, error) {
		res, err := client.CommitGitChanges(ctx, apiclient.GitForge{}, in.Owner, in.Repo, apiclient.GitCommitRequest{
			Base: in.Base, Branch: in.Branch, Message: in.Message, OpenPR: in.OpenPR,
			Changes: []apiclient.GitChange{{Path: in.Path, Content: in.Content}},
		})
		if err != nil {
			return nil, apiclient.GitCommitResult{}, fmt.Errorf("commit %s to %s/%s: %w", in.Path, in.Owner, in.Repo, err)
		}
		return nil, res, nil
	})

	addTool(server, &mcp.Tool{
		Name:        "git_pr_open",
		Description: "Open a pull request from an existing branch.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in gitPROpenInput) (*mcp.CallToolResult, apiclient.GitPullRequest, error) {
		pr, err := client.OpenGitPullRequest(ctx, apiclient.GitForge{}, in.Owner, in.Repo, apiclient.GitPullRequestRequest{Head: in.Head, Base: in.Base, Title: in.Title, Body: in.Body})
		if err != nil {
			return nil, apiclient.GitPullRequest{}, fmt.Errorf("open pull request in %s/%s: %w", in.Owner, in.Repo, err)
		}
		return nil, pr, nil
	})

	addTool(server, &mcp.Tool{
		Name:        "git_export_app",
		Description: "Export an app as levelrail.yaml to a branch as the bot. Env values stay placeholders; may be held for approval.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in gitExportInput) (*mcp.CallToolResult, apiclient.IaCExportResult, error) {
		res, err := client.ExportAppToGit(ctx, in.App, apiclient.IaCExportRequest{Repo: in.Repo, Path: in.Path, DriftOnly: in.DriftOnly, OpenPR: in.OpenPR})
		if err != nil {
			return nil, apiclient.IaCExportResult{}, fmt.Errorf("export %s to %s: %w", in.App, in.Repo, err)
		}
		return nil, res, nil
	})
}
