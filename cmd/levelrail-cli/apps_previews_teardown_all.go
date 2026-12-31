package main

import (
	"context"
	"fmt"
	"io"
)

type previewTeardownRow struct {
	PRNumber int    `json:"pr_number"`
	Status   string `json:"status"`
	Error    string `json:"error,omitempty"`
}

// runAppsPreviewsTeardownAll removes every preview of one app, reporting each.
// A partial (207) removal is a failure: the preview stays listed and is retried.
func runAppsPreviewsTeardownAll(ctx context.Context, client *Client, app string, yes, jsonOut bool, of outputFlags, stdout, stderr io.Writer) int {
	list, err := client.ListPreviewEnvironments(ctx, app)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("list previews of app %q: %w", app, err))
	}
	rows := make([]previewTeardownRow, 0, len(list))
	failed := false
	for _, p := range list {
		row := previewTeardownRow{PRNumber: p.PRNumber, Status: "would remove"}
		if yes {
			row.Status = "removed"
			if err := client.TeardownPreviewEnvironment(ctx, app, p.PRNumber); err != nil {
				row.Status, row.Error, failed = "failed", err.Error(), true
			}
		}
		rows = append(rows, row)
	}
	code := writeResult(stdout, stderr, of, rows, func() {
		for _, r := range rows {
			_, _ = fmt.Fprintf(stdout, "pr #%d: %s %s\n", r.PRNumber, r.Status, r.Error)
		}
		if !yes && len(rows) > 0 {
			_, _ = fmt.Fprintln(stdout, "nothing was removed; add --yes to tear these down")
		}
	})
	if code == exitOK && failed {
		return exitCheckFailed
	}
	return code
}
