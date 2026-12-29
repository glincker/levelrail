package mcptools

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type pruneSystemInput struct {
	Confirm bool `json:"confirm" jsonschema:"must be true, the removal cannot be undone"`
}

func registerSystemTools(server *mcp.Server, client *apiclient.Client) {
	addTool(server, &mcp.Tool{
		Name:        "get_system_doctor",
		Description: "Local preflight: Docker, disk, ingress ports, database. Read only; same report as 'levelrail-cli doctor'.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, _ struct{}) (*mcp.CallToolResult, apiclient.SystemDoctorResource, error) {
		report, err := client.GetSystemDoctor(ctx)
		if err != nil {
			return nil, apiclient.SystemDoctorResource{}, fmt.Errorf("get system doctor report: %w", err)
		}
		return nil, report, nil
	})

	addTool(server, &mcp.Tool{
		Name:        "get_system_status",
		Description: "Control plane configured signals: secrets, telemetry, alerts, Docker reachability, data disk. Lighter than get_system_doctor.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, _ struct{}) (*mcp.CallToolResult, apiclient.SystemStatusResource, error) {
		status, err := client.GetSystemStatus(ctx)
		if err != nil {
			return nil, apiclient.SystemStatusResource{}, fmt.Errorf("get system status: %w", err)
		}
		return nil, status, nil
	})

	addTool(server, &mcp.Tool{
		Name:        "get_onboarding_status",
		Description: "First-run state and setup steps; call this first.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, _ struct{}) (*mcp.CallToolResult, onboardingStatus, error) {
		state, err := client.GetOnboardingState(ctx)
		if err != nil {
			return nil, onboardingStatus{}, fmt.Errorf("get onboarding status: %w", err)
		}
		out := onboardingStatus{OnboardingStateResource: state}
		// An older server has no setup guide; the first-run state still answers.
		if guide, err := client.GetSetupGuide(ctx); err == nil {
			out.Next, out.Steps = guide.NextStep, setupStepLines(guide)
		}
		return nil, out, nil
	})

	addTool(server, &mcp.Tool{
		Name:        "get_firewall_exposure",
		Description: "Published container ports reachable from outside, per node, with severity and explanation (Docker bypasses ufw).",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, _ struct{}) (*mcp.CallToolResult, exposureSummary, error) {
		report, err := client.GetExposure(ctx, "", false)
		if err != nil {
			return nil, exposureSummary{}, fmt.Errorf("get firewall exposure: %w", err)
		}
		return nil, summarizeExposure(report), nil
	})

	addTool(server, &mcp.Tool{
		Name:        "prune_system",
		Description: "Remove stopped containers, dangling images, unused volumes and build cache fleet-wide, never anything an app or database still desires. Needs confirm=true.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in pruneSystemInput) (*mcp.CallToolResult, apiclient.SystemPruneResult, error) {
		if !in.Confirm {
			return nil, apiclient.SystemPruneResult{}, errors.New("prune_system needs confirm=true: it also removes anonymous volumes no app owns")
		}
		result, err := client.PruneSystem(ctx)
		if err != nil {
			return nil, apiclient.SystemPruneResult{}, fmt.Errorf("prune system: %w", err)
		}
		return nil, result, nil
	})
}

type onboardingStatus struct {
	apiclient.OnboardingStateResource
	Next  string   `json:"next,omitempty"`
	Steps []string `json:"steps,omitempty"`
}

// setupStepLines renders one line per step to keep the tool's context cost small.
func setupStepLines(g apiclient.SetupGuideResource) []string {
	lines := make([]string, 0, len(g.Steps))
	for _, s := range g.Steps {
		line := fmt.Sprintf("%s [%s] %s (%s)", s.ID, s.State, s.Title, s.Href)
		if s.Optional {
			line += " optional"
		}
		if len(s.BlockedBy) > 0 {
			line += " blocked by " + strings.Join(s.BlockedBy, ", ")
		}
		lines = append(lines, line)
	}
	return lines
}

type exposureSummaryItem struct {
	Node        string `json:"node"`
	Container   string `json:"container"`
	Port        int    `json:"port"`
	Protocol    string `json:"protocol"`
	Class       string `json:"class"`
	Severity    string `json:"severity"`
	Explanation string `json:"explanation"`
}

type exposureSummary struct {
	Exposed int                   `json:"exposed"`
	Items   []exposureSummaryItem `json:"items"`
}

func summarizeExposure(r apiclient.ExposureReport) exposureSummary {
	out := exposureSummary{Exposed: r.Exposed, Items: []exposureSummaryItem{}}
	for _, n := range r.Nodes {
		for _, f := range n.Findings {
			if f.Class == "exposed" || f.Class == "unknown" {
				out.Items = append(out.Items, exposureSummaryItem{n.NodeName, f.Container, f.HostPort, f.Protocol, f.Class, f.Severity, f.Explanation})
			}
		}
	}
	return out
}
