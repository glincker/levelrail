package main

import (
	"context"
	"fmt"
	"slices"

	"github.com/glincker/levelrail/internal/apiclient"
)

// affectedRebuild is what happened, or would happen, to one affected app.
type affectedRebuild struct {
	App      string `json:"app"`
	Status   string `json:"status"`
	DeployID string `json:"deploy_id,omitempty"`
	Detail   string `json:"detail,omitempty"`
}

type affectedRebuildReport struct {
	Rebuilds []affectedRebuild `json:"rebuilds"`
}

const (
	rebuildReady   = "ready"
	rebuildQueued  = "queued"
	rebuildSkipped = "skipped"
	rebuildFailed  = "failed"
)

// fixableApps lists the matched apps that have a fix version, once each.
func fixableApps(res apiclient.SupplyChainSearchResult) []string {
	// ref: d94ec909db88
	var apps []string
	for _, m := range res.Matches {
		if len(m.FixedVersions) > 0 && !slices.Contains(apps, m.App) {
			apps = append(apps, m.App)
		}
	}
	return apps
}

// rebuildAffected rebuilds one app at a time; one failure does not stop the rest.
func rebuildAffected(ctx context.Context, c cliCall, res apiclient.SupplyChainSearchResult, queue bool) int {
	report := affectedRebuildReport{Rebuilds: []affectedRebuild{}}
	var failure error
	for _, app := range fixableApps(res) {
		item := affectedRebuild{App: app}
		status, err := c.client.GetBaseImage(ctx, app)
		switch {
		case err != nil:
			item.Status, item.Detail = rebuildFailed, err.Error()
			failure = err
		case !status.Rebuild.Available:
			item.Status, item.Detail = rebuildSkipped, status.Rebuild.Reason
		case !queue:
			item.Status = rebuildReady
		default:
			queued, err := c.client.RebuildBaseImage(ctx, app, apiclient.BaseImageRebuildRequest{})
			if err != nil {
				item.Status, item.Detail = rebuildFailed, err.Error()
				failure = err
			} else {
				item.Status, item.DeployID = rebuildQueued, queued.DeployID
			}
		}
		report.Rebuilds = append(report.Rebuilds, item)
	}
	code := c.render(report, func() {
		if len(report.Rebuilds) == 0 {
			_, _ = fmt.Fprintln(c.stdout, "no affected app has a known fix")
			return
		}
		for _, r := range report.Rebuilds {
			_, _ = fmt.Fprintf(c.stdout, "%s: %s %s\n", asciiOnly(r.App), r.Status, asciiOnly(r.DeployID+r.Detail))
		}
		if !queue {
			_, _ = fmt.Fprintln(c.stdout, "nothing was rebuilt, add --yes to queue the ready apps")
		}
	})
	if failure != nil {
		// The report already is the one document on stdout.
		err := fmt.Errorf("rebuild affected apps: %w", failure)
		_, _ = fmt.Fprintln(c.stderr, err)
		return exitCodeForError(err)
	}
	return code
}
