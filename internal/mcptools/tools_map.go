package mcptools

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/glincker/levelrail/internal/apiclient"
)

type getMapInput struct {
	View   string `json:"view" jsonschema:"topology|groups|health|changes"`
	Target string `json:"target,omitempty" jsonschema:"project id (groups, topology) or app (health, changes)"`
	Window string `json:"window,omitempty" jsonschema:"lookback, 24h or 7d"`
}

type getMapOutput struct {
	View string `json:"view"`
	Data any    `json:"data"`
}

// parseMapWindow accepts Go durations plus a day suffix.
func parseMapWindow(s string) (time.Duration, error) {
	// ref: 5dcb52cb82f5
	s = strings.TrimSpace(s)
	if s == "" {
		return 24 * time.Hour, nil
	}
	if d, ok := strings.CutSuffix(s, "d"); ok {
		n, err := strconv.Atoi(d)
		if err != nil || n <= 0 {
			return 0, fmt.Errorf("bad window %q", s)
		}
		return time.Duration(n) * 24 * time.Hour, nil
	}
	d, err := time.ParseDuration(s)
	if err != nil || d <= 0 {
		return 0, fmt.Errorf("bad window %q", s)
	}
	return d, nil
}

// registerMapTools adds one read tool for the project map; the server
// routes apply the same read ability checks as the dashboard.
func registerMapTools(server *mcp.Server, client *apiclient.Client) {
	addTool(server, &mcp.Tool{
		Name:        "get_map",
		Description: "Read the map: topology graph, project groups, app health timeline or recent changes. Names, statuses, times.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in getMapInput) (*mcp.CallToolResult, getMapOutput, error) {
		out := getMapOutput{View: in.View}
		switch in.View {
		case "topology":
			var (
				g   apiclient.ProjectTopologyResource
				err error
			)
			if in.Target == "" {
				g, err = client.GetTopology(ctx)
			} else {
				g, err = client.GetProjectTopology(ctx, in.Target)
			}
			if err != nil {
				return nil, out, fmt.Errorf("get topology: %w", err)
			}
			out.Data = g
		case "groups":
			if in.Target == "" {
				return nil, out, fmt.Errorf("view groups needs a project target")
			}
			gs, err := client.ListProjectGroups(ctx, in.Target)
			if err != nil {
				return nil, out, fmt.Errorf("list groups of project %q: %w", in.Target, err)
			}
			out.Data = gs
		case "health", "changes":
			if in.Target == "" {
				return nil, out, fmt.Errorf("view %s needs an app target", in.View)
			}
			d, err := parseMapWindow(in.Window)
			if err != nil {
				return nil, out, err
			}
			if in.View == "changes" {
				c, err := client.GetAppChanges(ctx, in.Target, time.Time{}, d.String())
				if err != nil {
					return nil, out, fmt.Errorf("get changes for app %q: %w", in.Target, err)
				}
				out.Data = c
				break
			}
			now := time.Now().UTC()
			h, err := client.GetAppIncidentTimeline(ctx, in.Target, now.Add(-d).Format(time.RFC3339), now.Format(time.RFC3339))
			if err != nil {
				return nil, out, fmt.Errorf("get health for app %q: %w", in.Target, err)
			}
			out.Data = h
		default:
			return nil, out, fmt.Errorf("view must be topology, groups, health or changes")
		}
		return nil, out, nil
	})
}
