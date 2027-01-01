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
	Target string `json:"target,omitempty" jsonschema:"project id or app"`
	Window string `json:"window,omitempty" jsonschema:"changes max 24h, health 31d"`
}

type getMapOutput struct {
	View string `json:"view"`
	Data any    `json:"data"`
}

const (
	mapChangesMaxWindow = 24 * time.Hour // the changes route rejects more
	mapHealthMaxDays    = 31
)

// parseMapWindow accepts Go durations plus a day suffix, capped at limit.
func parseMapWindow(s string, limit time.Duration) (time.Duration, error) {
	// ref: 5dcb52cb82f5
	s = strings.TrimSpace(s)
	if s == "" {
		return min(24*time.Hour, limit), nil
	}
	var d time.Duration
	if n, ok := strings.CutSuffix(s, "d"); ok {
		days, err := strconv.Atoi(n)
		if err != nil || days <= 0 || days > mapHealthMaxDays {
			return 0, fmt.Errorf("bad window %q: days must be 1 to %d", s, mapHealthMaxDays)
		}
		d = time.Duration(days) * 24 * time.Hour
	} else {
		var err error
		if d, err = time.ParseDuration(s); err != nil || d <= 0 {
			return 0, fmt.Errorf("bad window %q", s)
		}
	}
	if d > limit {
		return 0, fmt.Errorf("window %q is over the %s limit for this view", s, limit)
	}
	return d, nil
}

// registerMapTools adds one read tool for the project map; the server
// routes apply the same read ability checks as the dashboard.
func registerMapTools(server *mcp.Server, client *apiclient.Client) {
	addTool(server, &mcp.Tool{
		Name:        "get_map",
		Description: "Read the map: topology, groups, health, changes.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in getMapInput) (*mcp.CallToolResult, getMapOutput, error) {
		out := getMapOutput{View: in.View}
		if in.Target != "" && !appNamePattern().MatchString(in.Target) {
			return nil, out, fmt.Errorf("target %q is not a valid app name or project id", in.Target)
		}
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
				return nil, out, fmt.Errorf("view groups needs target set to a project name")
			}
			gs, err := client.ListProjectGroups(ctx, in.Target)
			if err != nil {
				return nil, out, fmt.Errorf("list groups of project %q: %w", in.Target, err)
			}
			out.Data = gs
		case "health", "changes":
			if in.Target == "" {
				return nil, out, fmt.Errorf("view %s needs target set to an app name", in.View)
			}
			limit := time.Duration(mapHealthMaxDays) * 24 * time.Hour
			if in.View == "changes" {
				limit = mapChangesMaxWindow
			}
			d, err := parseMapWindow(in.Window, limit)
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
