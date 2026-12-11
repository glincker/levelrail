package mcptools

import (
	"context"
	"fmt"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/glincker/levelrail/internal/apiclient"
)

type projectInput struct {
	Project string `json:"project" jsonschema:"the project's name or id"`
}

type createProjectRestorePointInput struct {
	Project  string `json:"project" jsonschema:"the project's name or id"`
	Label    string `json:"label,omitempty" jsonschema:"optional label for the point"`
	TargetID string `json:"target_id,omitempty" jsonschema:"backup target id; default the project's own"`
}

type restorePointRow struct {
	ID          string `json:"id"`
	Label       string `json:"label,omitempty"`
	Status      string `json:"status"`
	Error       string `json:"error,omitempty"`
	CreatedAt   string `json:"created_at"`
	Restored    string `json:"restored_at,omitempty"`
	Items       int    `json:"items"`
	ItemsFailed int    `json:"items_failed"`
}

type projectRestorePointList struct {
	Points []restorePointRow `json:"points"`
}

type updateCenterRow struct {
	Class   string   `json:"class"`
	Status  string   `json:"status"`
	Pending int      `json:"pending"`
	Unknown int      `json:"unknown"`
	Risk    string   `json:"risk,omitempty"`
	Items   []string `json:"items,omitempty"`
}

type updateCenterSummary struct {
	Classes      []updateCenterRow `json:"classes"`
	PendingTotal int               `json:"pending_total"`
	UnknownTotal int               `json:"unknown_total"`
}

func restorePointSummary(p apiclient.ProjectRestorePoint) restorePointRow {
	row := restorePointRow{ID: p.ID, Label: p.Label, Status: p.Status, Error: p.Error, CreatedAt: p.CreatedAt, Restored: p.RestoredAt, Items: len(p.Items)}
	for _, it := range p.Items {
		if it.Error != "" {
			row.ItemsFailed++
		}
	}
	return row
}

// registerSurface174Tools adds project restore points, the update center and the UPS reading.
func registerSurface174Tools(server *mcp.Server, client *apiclient.Client) {
	// ref: d36c9929d807
	addTool(server, &mcp.Tool{
		Name:        "list_project_restore_points",
		Description: "List a project's restore points, newest first, with the apps, databases and volumes each one captured and their status. Untrusted labels and errors.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in projectInput) (*mcp.CallToolResult, projectRestorePointList, error) {
		points, err := client.ListProjectRestorePoints(ctx, in.Project)
		if err != nil {
			return nil, projectRestorePointList{}, fmt.Errorf("list restore points for project %q: %w", in.Project, err)
		}
		rows := make([]restorePointRow, 0, len(points))
		for _, p := range points {
			rows = append(rows, restorePointSummary(p))
		}
		return nil, projectRestorePointList{Points: rows}, nil
	})

	addTool(server, &mcp.Tool{
		Name:        "create_project_restore_point",
		Description: "Capture a restore point of a project now: current deploys plus a backup of each database and volume. Restoring stays a human step; only with --allow-write.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in createProjectRestorePointInput) (*mcp.CallToolResult, restorePointRow, error) {
		point, err := client.CreateProjectRestorePoint(ctx, in.Project, apiclient.CreateProjectRestorePointRequest{Label: in.Label, TargetID: in.TargetID})
		if err != nil {
			return nil, restorePointRow{}, fmt.Errorf("create restore point for project %q: %w", in.Project, err)
		}
		return nil, restorePointSummary(point), nil
	})

	addTool(server, &mcp.Tool{
		Name:        "get_update_center",
		Description: "Everything with a pending update in one view: per class the pending count, risk, how to undo and a link, plus totals. Untrusted names and notes.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, _ struct{}) (*mcp.CallToolResult, updateCenterSummary, error) {
		res, err := client.GetUpdateCenter(ctx)
		if err != nil {
			return nil, updateCenterSummary{}, fmt.Errorf("get update center: %w", err)
		}
		out := updateCenterSummary{Classes: make([]updateCenterRow, 0, len(res.Classes)), PendingTotal: res.PendingTotal, UnknownTotal: res.UnknownTotal}
		for _, c := range res.Classes {
			row := updateCenterRow{Class: c.Class, Status: c.Status, Pending: c.Pending, Unknown: c.Unknown, Risk: c.Risk}
			for _, it := range c.Items {
				row.Items = append(row.Items, it.Name+" "+it.Current+" -> "+it.Target+" ("+it.Risk+")")
			}
			out.Classes = append(out.Classes, row)
		}
		return nil, out, nil
	})

	addTool(server, &mcp.Tool{
		Name:        "get_ups_status",
		Description: "The last UPS reading (charge, runtime, status) and which apps an ordered low-battery stop is holding. Never returns the NUT password.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, _ struct{}) (*mcp.CallToolResult, apiclient.UPSStatus, error) {
		res, err := client.GetUPS(ctx)
		if err != nil {
			return nil, apiclient.UPSStatus{}, fmt.Errorf("get ups status: %w", err)
		}
		return nil, res, nil
	})
}
