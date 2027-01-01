package mcptools

import (
	"context"
	"fmt"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// defaultLogsWindow mirrors cmd/levelrail-cli's own default lookback
// window for "apps logs" (apps_logs.go's defaultLogsWindow): what
// get_app_logs searches when the caller doesn't set since.
const defaultLogsWindow = time.Hour

// defaultLogTail and maxLogTail bound get_app_logs' response: an MCP
// tool call returns one response, not a stream, so this is a real
// search plus a hard client-side cap, never an unbounded dump into the
// calling agent's context.
const (
	defaultLogTail = 200
	maxLogTail     = 200
)

const (
	defaultAppsPage = 50
	maxAppsPage     = 200
)

type listAppsInput struct {
	Limit       int    `json:"limit,omitempty" jsonschema:"page size, default 50, max 200"`
	Offset      int    `json:"offset,omitempty"`
	Environment string `json:"environment,omitempty" jsonschema:"only apps in this environment"`
	Fields      string `json:"fields,omitempty" jsonschema:"keys to keep per item"`
}

type listAppsOutput struct {
	Apps       []apiclient.AppResource `json:"apps"`
	Total      int                     `json:"total"`
	NextOffset int                     `json:"next_offset,omitempty"`
}

// appProcessStatus leaves out the command: it can carry inline credentials.
type appProcessStatus struct {
	Name     string `json:"name"`
	Replicas int    `json:"replicas"`
}

type appStatusOutput struct {
	Conditions []apiclient.ConditionResource `json:"conditions"`
	Processes  []appProcessStatus            `json:"processes,omitempty"`
	// ReleaseStatus is empty when the app has no release command. Its output is never copied.
	ReleaseStatus string `json:"release_status,omitempty"`
	ProcessesNote string `json:"processes_note,omitempty"`
}

func appStatus(ctx context.Context, client *apiclient.Client, name string) (appStatusOutput, error) {
	conditions, err := client.GetDeployStatus(ctx, name)
	if err != nil {
		return appStatusOutput{}, fmt.Errorf("get status for app %q: %w", name, err)
	}
	out := appStatusOutput{Conditions: conditions}
	procs, err := client.GetAppProcesses(ctx, name)
	if err != nil {
		// Conditions still answer the question when processes cannot be read.
		out.ProcessesNote = "processes could not be read: " + err.Error()
		return out, nil
	}
	for _, p := range procs.Processes {
		out.Processes = append(out.Processes, appProcessStatus{Name: p.Name, Replicas: p.Replicas})
	}
	if procs.Release != nil {
		out.ReleaseStatus = procs.Release.Status
	}
	return out, nil
}

func registerAppTools(server *mcp.Server, client *apiclient.Client) {
	addTool(server, &mcp.Tool{
		Name:        "list_apps",
		Description: "List apps (name, image, port, domains, limits), 50 per page. Pass next_offset as offset for more.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in listAppsInput) (*mcp.CallToolResult, listAppsOutput, error) {
		limit := in.Limit
		if limit <= 0 {
			limit = defaultAppsPage
		}
		limit = min(limit, maxAppsPage)
		page, err := client.ListAppsPage(ctx, apiclient.ListAppsOptions{Limit: limit, Offset: max(in.Offset, 0), Environment: in.Environment})
		if err != nil {
			return nil, listAppsOutput{}, fmt.Errorf("list apps: %w", err)
		}
		return nil, listAppsOutput{Apps: page.Items, Total: page.TotalCount, NextOffset: page.NextOffset}, nil
	})

	addTool(server, &mcp.Tool{
		Name:        "get_app",
		Description: "App desired state: image, port, domains, env, resources, health checks, command, volumes, mounts.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in appNameInput) (*mcp.CallToolResult, apiclient.AppResource, error) {
		app, err := client.GetApp(ctx, in.Name)
		if err != nil {
			return nil, apiclient.AppResource{}, fmt.Errorf("get app %q: %w", in.Name, err)
		}
		return nil, app, nil
	})

	addTool(server, &mcp.Tool{
		Name:        "deploy_app",
		Description: "Deploy a new image tag. Async; wait=true returns outcome and diagnosis. Protected environments need confirm and another human's approval.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in deployAppWaitInput) (*mcp.CallToolResult, deployAppOutput, error) {
		result, err := client.DeployAppWith(ctx, in.Name, apiclient.DeployTriggerRequest{Image: in.Image, Confirm: in.Confirm, Message: in.Message})
		if err != nil {
			return nil, deployAppOutput{}, fmt.Errorf("deploy app %q to image %q: %w", in.Name, in.Image, err)
		}
		out := deployAppOutput{DeployTriggerResult: result, WebURL: deployWebURL(ctx, client, in.Name, result.DeployID)}
		if in.Wait && result.PendingApproval == nil {
			target := result.DeployID
			if target == "" {
				target = "latest"
				out.WaitNote = "server returned no deploy_id; waited on the newest deploy, which may be another one"
			}
			w, err := waitDeploy(ctx, client, in.Name, target, in.MaxWaitSeconds)
			if err != nil {
				return nil, out, fmt.Errorf("deploy app %q started, wait failed: %w", in.Name, err)
			}
			out.Wait = &w
		}
		return nil, out, nil
	})

	addTool(server, withBareChoices[deployComposeInput](&mcp.Tool{
		Name:        "deploy_compose",
		Description: "Deploy Compose YAML as an app, one service per compose service. Run preview_compose first.",
	}), func(ctx context.Context, _ *mcp.CallToolRequest, in deployComposeInput) (*mcp.CallToolResult, apiclient.ComposeDeployResult, error) {
		if err := refuseOpenPorts(in.Choices); err != nil {
			return nil, apiclient.ComposeDeployResult{}, err
		}
		if len(in.Choices) > 0 {
			if err := requireChoiceSupport(ctx, client, []byte(in.Compose), in.Choices); err != nil {
				return nil, apiclient.ComposeDeployResult{}, err
			}
		}
		result, err := client.DeployComposeWithVariables(ctx, in.Name, []byte(in.Compose), in.Variables, in.Choices)
		if err != nil {
			return nil, apiclient.ComposeDeployResult{}, fmt.Errorf("deploy compose to app %q: %w", in.Name, err)
		}
		return nil, result, nil
	})

	addTool(server, &mcp.Tool{
		Name:        "rollback_app",
		Description: "Point an app back at an older image tag, async, same approval gate as deploy_app. Prefer rollback_app_to_deploy.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in deployAppInput) (*mcp.CallToolResult, apiclient.DeployTriggerResult, error) {
		result, err := client.DeployAppWith(ctx, in.Name, apiclient.DeployTriggerRequest{Image: in.Image, Confirm: in.Confirm, Rollback: true})
		if err != nil {
			return nil, apiclient.DeployTriggerResult{}, fmt.Errorf("roll back app %q to image %q: %w", in.Name, in.Image, err)
		}
		return nil, result, nil
	})

	addTool(server, &mcp.Tool{
		Name:        "rollback_app_to_deploy",
		Description: "Roll back to a past succeeded attempt, pinned by digest. Same freeze and approval gate as deploy_app. Async.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in rollbackToDeployInput) (*mcp.CallToolResult, apiclient.DeployTriggerResult, error) {
		result, err := client.RollbackToDeploy(ctx, in.Name, in.DeployID, apiclient.RollbackToRequest{
			Confirm:        in.Confirm,
			OverrideFreeze: in.OverrideFreeze,
			OverrideReason: in.OverrideReason,
		})
		if err != nil {
			return nil, apiclient.DeployTriggerResult{}, fmt.Errorf("roll back app %q to deploy %q: %w", in.Name, in.DeployID, err)
		}
		return nil, result, nil
	})

	addTool(server, &mcp.Tool{
		Name:        "clone_app",
		Description: "Copy an app, never volumes. Domains need domain_suffix; secrets need copy_secrets and read:sensitive.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in cloneAppInput) (*mcp.CallToolResult, apiclient.AppResource, error) {
		app, err := client.CloneAppWith(ctx, in.Name, apiclient.CloneAppRequest{NewName: in.NewName, CopySecrets: in.CopySecrets, DomainSuffix: in.DomainSuffix, EnvironmentID: in.EnvironmentID, Domains: cloneDomainMode(in.DomainSuffix)})
		if err != nil {
			return nil, apiclient.AppResource{}, fmt.Errorf("clone app %q to %q: %w", in.Name, in.NewName, err)
		}
		return nil, app, nil
	})

	addTool(server, &mcp.Tool{
		Name:        "list_app_images",
		Description: "Local image tags under an app's image repo, newest first, for deploy_app or rollback_app.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in appNameInput) (*mcp.CallToolResult, []apiclient.ImageResource, error) {
		images, err := client.ListAppImages(ctx, in.Name)
		if err != nil {
			return nil, nil, fmt.Errorf("list images for app %q: %w", in.Name, err)
		}
		return nil, images, nil
	})

	addTool(server, &mcp.Tool{
		Name:        "restart_app",
		Description: "Recreate an app's container, same image.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in appNameInput) (*mcp.CallToolResult, apiclient.AppResource, error) {
		app, err := client.RestartApp(ctx, in.Name)
		if err != nil {
			return nil, apiclient.AppResource{}, fmt.Errorf("restart app %q: %w", in.Name, err)
		}
		return nil, app, nil
	})

	addTool(server, &mcp.Tool{
		Name:        "retry_app_release",
		Description: "Rerun a failed release command.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in appNameInput) (*mcp.CallToolResult, retryReleaseOutput, error) {
		if err := client.RetryAppRelease(ctx, in.Name); err != nil {
			return nil, retryReleaseOutput{}, fmt.Errorf("retry release of app %q: %w", in.Name, err)
		}
		return nil, retryReleaseOutput{Started: true}, nil
	})

	addTool(server, &mcp.Tool{
		Name:        "get_app_status",
		Description: "App's current conditions, process replicas and release status.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in appNameInput) (*mcp.CallToolResult, appStatusOutput, error) {
		out, err := appStatus(ctx, client, in.Name)
		return nil, out, err
	})

	addTool(server, &mcp.Tool{
		Name:        "list_deploys",
		Description: "An app's deploy and reconcile conditions, no history.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in appNameInput) (*mcp.CallToolResult, []apiclient.ConditionResource, error) {
		conditions, err := client.GetDeployStatus(ctx, in.Name)
		if err != nil {
			return nil, nil, fmt.Errorf("list deploys for app %q: %w", in.Name, err)
		}
		return nil, conditions, nil
	})

	addTool(server, &mcp.Tool{
		Name:        "get_app_logs",
		Description: "Stored logs in a time window (not live), 200 max.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in appLogsInput) (*mcp.CallToolResult, []apiclient.LogEntryResource, error) {
		window := defaultLogsWindow
		if in.Since != "" {
			d, err := time.ParseDuration(in.Since)
			if err != nil {
				return nil, nil, fmt.Errorf("get logs for app %q: invalid since %q: %w", in.Name, in.Since, err)
			}
			window = d
		}
		to := time.Now()
		from := to.Add(-window)

		entries, err := client.QueryLogs(ctx, in.Name, from, to, in.Query)
		if err != nil {
			return nil, nil, fmt.Errorf("get logs for app %q: %w", in.Name, err)
		}
		return nil, tailLogEntries(entries, in.Tail), nil
	})

	addTool(server, &mcp.Tool{
		Name:        "get_deploy",
		Description: "One deploy attempt (or \"latest\"): status, image, commit and, on failure, cause, log excerpt and fix.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in getDeployInput) (*mcp.CallToolResult, apiclient.DeployAttemptResource, error) {
		id := in.DeployID
		if id == "" {
			id = "latest"
		}
		attempt, err := client.GetDeploy(ctx, in.Name, id)
		if err != nil {
			return nil, apiclient.DeployAttemptResource{}, fmt.Errorf("get deploy %q for app %q: %w", id, in.Name, err)
		}
		return nil, attempt, nil
	})

	addTool(server, &mcp.Tool{
		Name:        "list_deploy_attempts",
		Description: "An app's deploy attempts, newest first: trigger, status, image, commit, times.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in listDeployAttemptsInput) (*mcp.CallToolResult, []apiclient.DeployAttemptResource, error) {
		attempts, err := client.ListDeployAttemptsFiltered(ctx, in.Name, apiclient.DeployAttemptFilter{Branch: in.Branch, Author: in.Author, Commit: in.Commit, Status: in.Status, Query: in.Query, Limit: in.Limit})
		if err != nil {
			return nil, nil, fmt.Errorf("list deploy attempts for app %q: %w", in.Name, err)
		}
		return nil, attempts, nil
	})

	addTool(server, &mcp.Tool{
		Name:        "get_deploy_sbom",
		Description: "One deploy's SBOM summary; default the newest with one.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in deployRefInput) (*mcp.CallToolResult, apiclient.SBOMSummary, error) {
		id, err := supplyChainDeploy(ctx, client, in, true)
		if err != nil {
			return nil, apiclient.SBOMSummary{}, err
		}
		sum, err := client.GetSBOM(ctx, in.Name, id)
		if err != nil {
			return nil, apiclient.SBOMSummary{}, fmt.Errorf("get sbom of deploy %q for app %q: %w", id, in.Name, err)
		}
		return nil, sum, nil
	})

	addTool(server, &mcp.Tool{
		Name:        "get_deploy_vulnerabilities",
		Description: "One deploy's vulnerability scan and gate decision.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in deployRefInput) (*mcp.CallToolResult, apiclient.VulnReport, error) {
		id, err := supplyChainDeploy(ctx, client, in, false)
		if err != nil {
			return nil, apiclient.VulnReport{}, err
		}
		rep, err := client.GetVulnerabilities(ctx, in.Name, id)
		if err != nil {
			return nil, apiclient.VulnReport{}, fmt.Errorf("get vulnerabilities of deploy %q for app %q: %w", id, in.Name, err)
		}
		return nil, rep, nil
	})
}

type deployRefInput struct {
	Name     string `json:"name" jsonschema:"app name"`
	DeployID string `json:"deploy_id,omitempty" jsonschema:"deploy attempt id; omit for the newest deploy with data"`
}

func supplyChainDeploy(ctx context.Context, client *apiclient.Client, in deployRefInput, needSBOM bool) (string, error) {
	if in.DeployID != "" {
		return in.DeployID, nil
	}
	a, ok, err := client.FindDeployAttempt(ctx, in.Name, func(a apiclient.DeployAttemptResource) bool {
		return a.SBOMPackages != nil && (needSBOM || a.VulnCounts != nil)
	})
	if err != nil {
		return "", fmt.Errorf("list deploy attempts for app %q: %w", in.Name, err)
	}
	if ok {
		return a.ID, nil
	}
	return "", fmt.Errorf("no deploy of app %q has supply chain data yet", in.Name)
}

// tailLogEntries applies get_app_logs' client-side "last N entries"
// bound: tail<=0 falls back to defaultLogTail, and any value above
// maxLogTail is clamped to it, so this tool's response is bounded
// regardless of what the caller asks for.
func tailLogEntries(entries []apiclient.LogEntryResource, tail int) []apiclient.LogEntryResource {
	switch {
	case tail <= 0:
		tail = defaultLogTail
	case tail > maxLogTail:
		tail = maxLogTail
	}
	if len(entries) > tail {
		return entries[len(entries)-tail:]
	}
	return entries
}

type listDeployAttemptsInput struct {
	Name   string `json:"name" jsonschema:"app name"`
	Branch string `json:"branch,omitempty"`
	Author string `json:"author,omitempty"`
	Commit string `json:"commit,omitempty" jsonschema:"commit SHA or prefix"`
	Status string `json:"status,omitempty" jsonschema:"attempt status, e.g. succeeded or failed"`
	Query  string `json:"query,omitempty" jsonschema:"free text match"`
	Limit  int    `json:"limit,omitempty"`
	Fields string `json:"fields,omitempty" jsonschema:"keys to keep per item"`
}

type appNameInput struct {
	Name string `json:"name" jsonschema:"app name"`
}

type retryReleaseOutput struct {
	Started bool `json:"started"`
}

type getDeployInput struct {
	Name     string `json:"name" jsonschema:"app name"`
	DeployID string `json:"deploy_id,omitempty" jsonschema:"the deploy attempt id, or latest (default)"`
}

type cloneAppInput struct {
	Name          string `json:"name" jsonschema:"the app to duplicate"`
	NewName       string `json:"new_name" jsonschema:"name for the new, cloned app"`
	CopySecrets   bool   `json:"copy_secrets,omitempty" jsonschema:"copy secrets; needs read:sensitive"`
	DomainSuffix  string `json:"domain_suffix,omitempty" jsonschema:"domain label suffix; omit for no domains"`
	EnvironmentID string `json:"environment_id,omitempty" jsonschema:"environment in the source project"`
}

type deployAppInput struct {
	Name    string `json:"name" jsonschema:"app name"`
	Image   string `json:"image" jsonschema:"image ref, e.g. registry.example.com/app:tag"`
	Confirm bool   `json:"confirm,omitempty" jsonschema:"true to confirm a protected environment, else 409"`
}

type deployAppWaitInput struct {
	deployAppInput
	Message        string `json:"message,omitempty" jsonschema:"say why in one line"`
	Wait           bool   `json:"wait,omitempty" jsonschema:"block for the outcome"`
	MaxWaitSeconds int    `json:"max_wait_seconds,omitempty" jsonschema:"wait cap in seconds"`
}

type deployAppOutput struct {
	apiclient.DeployTriggerResult
	Wait     *waitForDeployOutput `json:"wait,omitempty" jsonschema:"set when wait=true"`
	WaitNote string               `json:"wait_note,omitempty"`
	WebURL   string               `json:"web_url,omitempty" jsonschema:"dashboard page"`
}

// deployWebURL links the deploy, or the app when the server named none.
func deployWebURL(ctx context.Context, client *apiclient.Client, app, deployID string) string {
	base := client.PublicURL(ctx)
	if link := apiclient.DeployWebURL(base, deployID); link != "" {
		return link
	}
	return apiclient.AppWebURL(base, app)
}

type rollbackToDeployInput struct {
	Name           string `json:"name" jsonschema:"app name"`
	DeployID       string `json:"deploy_id" jsonschema:"id from list_deploy_attempts"`
	Confirm        bool   `json:"confirm,omitempty" jsonschema:"true to confirm a protected environment, else 409"`
	OverrideFreeze bool   `json:"override_freeze,omitempty" jsonschema:"override a freeze; needs override_reason"`
	OverrideReason string `json:"override_reason,omitempty" jsonschema:"reason for the freeze override"`
}

type deployComposeInput struct {
	Name    string `json:"name" jsonschema:"the app's name to create or update"`
	Compose string `json:"compose" jsonschema:"raw Compose YAML text, not a path"`
	// Variables answers a missing_variables refusal.
	Variables map[string]string `json:"variables,omitempty" jsonschema:"values for ${VAR}, secrets and configs"`
	// Choices answers port items from preview_compose.
	Choices []apiclient.ComposePortChoice `json:"choices,omitempty" jsonschema:"as in preview_compose"`
}

type appLogsInput struct {
	Name  string `json:"name" jsonschema:"app name"`
	Since string `json:"since,omitempty" jsonschema:"how far back to search, e.g. '1h', '30m'; default 1h"`
	Query string `json:"query,omitempty" jsonschema:"search phrase; empty matches all"`
	Tail  int    `json:"tail,omitempty" jsonschema:"newest entries, max 200 (default)"`
}

func cloneDomainMode(suffix string) string {
	if suffix == "" {
		return ""
	}
	return "suffix"
}
